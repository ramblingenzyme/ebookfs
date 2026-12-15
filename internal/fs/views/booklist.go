package views

import (
	"fmt"

	"github.com/ramblingenzyme/go9p/fs"
	"github.com/ramblingenzyme/go9p/proto"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/registry"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/util/naming"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// bookListDir is a flat listing of bookDirs keyed by each book's title. Embed it in
// views that present an unordered set of books (all books, one author's books,
// search results).
//
// entries records, per book id, the entry name Add minted (plain title or
// disambiguated), so Remove deletes exactly what was added instead of
// re-deriving the name and guessing which form Add chose. The registry
// serializes Add/Remove under its own lock, so the map needs none.
type bookListDir struct {
	fs.StaticDir
	entries map[int64]string
}

func newBookListDir(stat *proto.Stat) *bookListDir {
	return &bookListDir{
		StaticDir: *fs.NewStaticDir(stat),
		entries:   make(map[int64]string),
	}
}

// disambiguatedName is the entry name for a book whose plain title collides with
// another book's. It takes the " (id)" suffix from the store's canonicalDir but
// not its FAT rules, since a 9P name keeps every character 9P allows.
//
// ponytail: Add checks the plain title for a collision but not the name it
// mints, so a book titled "Foo (2)" added before book 2 titled "Foo" loses one
// of them. Mint until the name is free if a library ever hits it.
func disambiguatedName(b *library.Book) string {
	return fmt.Sprintf("%s (%d)", naming.PathSafe(b.Title()), b.ID())
}

func (d *bookListDir) Add(dir *book.BookDir) {
	b := dir.Book()

	name := d.entryName(b)
	if name != naming.PathSafe(b.Title()) {
		vfile.AddChild(d, &namedBookDir{
			BookDir:  dir,
			baseStat: dir.Stat(),
			name:     disambiguatedName,
		})
	} else {
		vfile.AddChild(d, dir)
	}

	d.entries[b.ID()] = name
}

// entryName is the name Add gives b: its title, unless another book holds
// it. The lookup uses the PathSafe title, since that is the name BookDir.Stat
// reports; the raw one would miss the collision.
func (d *bookListDir) entryName(b *library.Book) string {
	name := naming.PathSafe(b.Title())
	if child, ok := d.Children()[name].(interface{ Book() *library.Book }); ok && child.Book().ID() != b.ID() {
		return disambiguatedName(b)
	}

	return name
}

func (d *bookListDir) Remove(dir *book.BookDir) {
	id := dir.Book().ID()
	if name, ok := d.entries[id]; ok {
		d.DeleteChild(name)
		delete(d.entries, id)
	}
}

// Unmoved holds when the book is listed under the name Add would give it now.
// A view that embeds bookListDir but filters or ranks its books must override
// it, or an edit that changes membership skips the re-filing.
func (d *bookListDir) Unmoved(old, updated *library.Book) bool {
	name, ok := d.entries[old.ID()]
	return ok && name == d.entryName(updated)
}

func (d *bookListDir) clear() {
	for id, name := range d.entries {
		d.DeleteChild(name)
		delete(d.entries, id)
	}
}

func NewAllBooksDir(reg *registry.BookRegistry) *bookListDir {
	d := newBookListDir(newDirStat(reg.FS(), "books"))
	reg.AddView(d)

	return d
}
