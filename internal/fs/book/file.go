package book

import (
	"fmt"
	"strings"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/fs/catalog"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

const (
	maxFieldSize = 1 << 20  // 1 MiB
	maxCoverSize = 32 << 20 // 32 MiB
)

// file is a file in a book's directory.
type file struct {
	ref

	identity string
	mode     plan9.Perm
	name     func(*library.Book) string
	length   func(*library.Book) int
	open     func(b *library.Book, mode uint8) (ninep.Handle, error)
}

// newFile names the file kind in its identity and leaves the listing out, so a
// file reached through two listings is one file to a client that caches.
func (r ref) newFile(kind string, mode plan9.Perm) *file {
	return &file{ref: r, identity: fmt.Sprintf("book/%d/%s", r.id, kind), mode: mode}
}

// Stat reports the book's version, so a client that caches can tell when to
// refetch. An edit to one field raises the version of every file.
func (f *file) Stat() (plan9.Dir, error) {
	e, err := f.get()
	if err != nil {
		return plan9.Dir{}, err
	}

	return f.stat(e), nil
}

func (f *file) stat(e catalog.Entry) plan9.Dir {
	d := vfile.Stat(f.name(e.Book), f.identity, f.mode)
	d.Qid.Vers = e.Version
	d.Length = uint64(f.length(e.Book))
	vfile.SetTime(&d, e.DateModified())

	return d
}

func (f *file) Open(mode uint8) (ninep.Handle, error) {
	e, err := f.get()
	if err != nil {
		return nil, err
	}

	return f.open(e.Book, mode)
}

// contentFile is the book file itself. Its handle keeps the file it opened, so
// a read finishes on the content it began with.
func (r ref) contentFile() *file {
	f := r.newFile("content", 0o444)
	f.name = (*library.Book).Filename
	f.length = func(b *library.Book) int { return int(b.Size()) }
	f.open = func(*library.Book, uint8) (ninep.Handle, error) {
		content, err := r.src.Library.Content(r.id)
		if err != nil {
			return nil, err
		}

		return vfile.ReadOnly(content), nil
	}

	return f
}

// fieldFile holds one field as text.
//
// ponytail: `: >` leaves the field alone, since only written bytes commit. A
// client that opens with OTRUNC could commit "" when that fid closes unwritten.
// Linux v9fs sends the truncate as a Twstat of length 0 instead, which the
// server accepts and ignores. It sends one before every > redirect's write, so
// committing there would make `echo Dune > title` fail validation. Commit ""
// only if the next write-mode close wrote nothing, once it can be checked
// against a kernel mount.
func (r ref) fieldFile(name string, fld field) *file {
	content := func(b *library.Book) string { return fld.get(b) + "\n" }

	f := r.newFile(name, 0o444)
	f.name = func(*library.Book) string { return name }
	f.length = func(b *library.Book) int { return len(content(b)) }
	f.open = func(b *library.Book, _ uint8) (ninep.Handle, error) {
		return vfile.Bytes([]byte(content(b))), nil
	}

	if fld.edits == nil {
		return f
	}

	f.mode = 0o644
	f.open = func(b *library.Book, mode uint8) (ninep.Handle, error) {
		edit := &vfile.Edit{Content: []byte(content(b)), Max: maxFieldSize}
		// adrs/0019-honour-open-truncation.md
		if mode&plan9.OTRUNC == 0 {
			edit.Seed = edit.Content
		}

		edit.Commit = r.commit(name, func(data []byte) (library.Edits, error) {
			return fld.edits(strings.TrimRight(string(data), "\n"))
		})

		return edit, nil
	}

	return f
}

// coverFile replaces the cover whole, so a write is not seeded with the old one.
func (r ref) coverFile(name string) *file {
	f := r.newFile("cover", 0o644)
	f.name = func(*library.Book) string { return name }
	f.length = func(b *library.Book) int { return int(b.CoverSize()) }
	f.open = func(_ *library.Book, mode uint8) (ninep.Handle, error) {
		edit := &vfile.Edit{Max: maxCoverSize, Commit: r.commit(name, func(data []byte) (library.Edits, error) {
			return library.Edits{Cover: &data}, nil
		})}

		if mode&3 == plan9.OWRITE {
			return edit, nil
		}

		content, err := r.src.Library.Content(r.id)
		if err != nil {
			return nil, err
		}
		defer content.Close()

		edit.Content, err = content.Cover()

		return edit, err
	}

	return f
}

// commit makes the edits parsed from what was written to the file called name.
// It logs a failure, since a mount drops the error a close returns.
func (r ref) commit(name string, parse func([]byte) (library.Edits, error)) func([]byte) error {
	return func(data []byte) error {
		edits, err := parse(data)
		if err == nil {
			_, err = r.src.Library.Edit(r.id, edits)
		}

		if err != nil {
			r.src.Log.Append(fmt.Sprintf("edit book %d %s", r.id, name), "error: "+err.Error())
		}

		return err
	}
}
