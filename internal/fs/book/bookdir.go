// Package book holds the per-book 9P directory (BookDir) and the concrete files
// it assembles from the vfile primitives.
package book

import (
	"fmt"
	"path/filepath"
	"sync/atomic"

	"github.com/ramblingenzyme/go9p/fs"
	"github.com/ramblingenzyme/go9p/proto"

	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/naming"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type ContentReader interface {
	Content(id int64) (library.Reader, error)
}

var (
	newStat    = vfile.NewStat
	newDirStat = vfile.NewDirStat
)

// BookDir is the stable directory identity for one book. The book snapshot is
// stored as an atomic.Pointer since 9P handlers run on concurrent goroutines
// without a shared lock for registry commits. Snapshots must remain immutable.
// Edits cause the pointer to be swapped.
//
// ponytail: go9p's AddChild sets a single parent, and one BookDir sits in
// books/, every by-x/ group, recent/ and each search result. The last AddChild
// wins and DeleteChild clears it, so `..` and fs.FullPath can name a search
// directory long after it closed. Most clients resolve `..` themselves. Give
// each view its own wrapper, or track the parent per walk in the go9p fork, if
// a client trips on it.
type BookDir struct {
	fs.StaticDir
	current atomic.Pointer[snapshot]
}

// snapshot pairs a book with its version, which starts at 1 and rises with
// each edit.
type snapshot struct {
	book    *library.Book
	version uint32
}

// Book returns the current snapshot. Callers needing a consistent view across
// several fields should call it once and read from the returned value.
func (d *BookDir) Book() *library.Book {
	return d.current.Load().book
}

// SetSnapshot atomically replaces the book snapshot. The registry calls this
// under its own lock while bracketing the swap with view remove/add; handler
// goroutines read the pointer with Book() and never observe a torn value.
func (d *BookDir) SetSnapshot(b *library.Book) {
	d.current.Store(&snapshot{book: b, version: d.current.Load().version + 1})
}

// Stat reports the book's title as the entry name, recomputed live so a title
// edit shows up wherever the bare BookDir is listed (all-books, by-author). The
// Qid stays fixed, so a client with the book open keeps its handle across a rename.
func (d *BookDir) Stat() proto.Stat {
	s := d.StaticDir.Stat()
	s.Name = naming.PathSafe(d.Book().Title())

	return s
}

// versionedFile reports its book's version as its Qid version, so a client that
// caches can tell when to refetch. An edit to one field raises the version of
// every file in the directory.
//
// ponytail: go9p opens a file and then asks for its Qid, so an edit between the
// two hands the client old content under the new version, and a caching client
// keeps it until the next edit. Read the Qid before opening in the go9p fork if
// a client is seen serving stale content.
type versionedFile struct {
	fs.File
	dir *BookDir
}

func (f *versionedFile) Stat() proto.Stat {
	// Loaded before the file's own Stat, so an edit between the two pairs the
	// old version with the new length, which only costs a client a refetch.
	version := f.dir.current.Load().version
	s := f.File.Stat()
	s.Qid.Vers = version

	return s
}

func (d *BookDir) addFile(f fs.File) {
	vfile.AddChild(&d.StaticDir, &versionedFile{File: f, dir: d})
}

func NewBookDir(f *fs.FS, lib ContentReader, edit func(int64, library.Edits) (*library.Book, error), book *library.Book) *BookDir {
	d := &BookDir{
		StaticDir: *fs.NewStaticDir(newDirStat(f, naming.PathSafe(book.Title()))),
	}
	d.current.Store(&snapshot{book: book, version: 1})

	d.addFile(newFieldFile(newStat(f, "id", 0o444), func() string { return fmt.Sprint(book.ID()) }, nil))

	// Child files read through d.Book so they always see the current snapshot,
	// not the one captured at construction.
	d.addFile(newContentFile(
		newStat(f, book.Filename(), 0o444),
		lib,
		d.Book,
	))

	// Editable fields route through the edit callback so the change is validated,
	// persisted, and bracketed by view remove/add (rehoming if the grouping or
	// name changed). get reads the live book; set constructs Edits for the field.
	addField := func(name string, fld field) {
		get := func() string { return fld.get(d.Book()) }
		set := func(s string) error {
			edits, err := fld.edits(s)
			if err != nil {
				return err
			}

			_, err = edit(d.Book().ID(), edits)

			return err
		}
		d.addFile(newFieldFile(newStat(f, name, 0o644), get, set))
	}

	for name, fld := range fields {
		addField(name, fld)
	}

	if book.Format() == library.FormatCBZ {
		addField(string(library.FieldVolume), volumeField)
	}

	d.addFile(newFieldFile(newStat(f, "pubdate", 0o444), func() string { return d.Book().Pubdate() }, nil))
	d.addFile(newFieldFile(newStat(f, "identifiers", 0o444), func() string {
		return formatIdentifiers(d.Book().Identifiers())
	}, nil))

	if book.CoverPath() != "" {
		d.addFile(newCoverFile(
			newStat(f, "cover"+filepath.Ext(book.CoverPath()), 0o644),
			lib,
			edit,
			d.Book,
		))
	}

	return d
}
