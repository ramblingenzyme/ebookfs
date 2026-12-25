// Package book holds the 9P directory of one book and the files in it.
package book

import (
	"fmt"
	"os"
	"path/filepath"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/fs/catalog"
	"github.com/ramblingenzyme/ebookfs/internal/fs/ctl"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type Library interface {
	Content(id int64) (library.Reader, error)
	Edit(id int64, e library.Edits) (*library.Book, error)
}

// Source is where every book directory gets its book.
type Source struct {
	*catalog.Catalog
	Library Library
	Log     *ctl.Log
}

// ref names a book. It reads the book from the catalog each time, so what holds
// a ref follows the book through edits.
type ref struct {
	src *Source
	id  int64
}

// get returns os.ErrNotExist once the book is deleted.
func (r ref) get() (catalog.Entry, error) { return r.src.Get(r.id) }

// Dir is one book in one listing.
type Dir struct {
	ref

	path string
	name func() string
}

// NewDir takes the path of the listing the book is in, since the same book in
// two listings is two directories. Linux ties a directory to one place by its
// Qid. name is called for every Stat.
func (s *Source) NewDir(id int64, listing string, name func() string) *Dir {
	return &Dir{ref: ref{s, id}, path: fmt.Sprintf("%s/%d", listing, id), name: name}
}

func (d *Dir) Stat() (plan9.Dir, error) {
	e, err := d.get()
	if err != nil {
		return plan9.Dir{}, err
	}

	s := vfile.Stat(d.name(), d.path, vfile.DirMode)
	s.Qid.Vers = e.Version
	vfile.SetTime(&s, e.DateModified())

	return s, nil
}

func (d *Dir) List() ([]ninep.Node, error) {
	e, err := d.get()
	if err != nil {
		return nil, err
	}

	files := d.files(e.Book)
	nodes := make([]ninep.Node, len(files))

	for i, f := range files {
		nodes[i] = f
	}

	return nodes, nil
}

func (d *Dir) Walk(name string) (ninep.Node, error) {
	e, err := d.get()
	if err != nil {
		return nil, err
	}

	for _, f := range d.files(e.Book) {
		if f.name(e.Book) == name {
			return f, nil
		}
	}

	return nil, os.ErrNotExist
}

func (d *Dir) files(b *library.Book) []*file {
	files := []*file{d.contentFile()}

	for name, fld := range fields {
		files = append(files, d.fieldFile(name, fld))
	}

	if b.Format() == library.FormatCBZ {
		files = append(files, d.fieldFile(string(library.FieldVolume), volumeField))
	}

	if b.CoverPath() != "" {
		files = append(files, d.coverFile("cover"+filepath.Ext(b.CoverPath())))
	}

	return files
}
