package fs

import (
	"fmt"
	"os"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/catalog"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/naming"
	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// listing names the books in one directory.
type listing struct {
	ids   []int64
	names map[int64]string
	byID  map[string]int64
}

// newListing gives each book the name entryName returns, or that name and the
// book's id if an earlier book has it. The store's directories take the same
// " (id)" suffix.
func newListing(books []*library.Book, entryName func(*library.Book) string) *listing {
	l := &listing{names: make(map[int64]string, len(books)), byID: make(map[string]int64, len(books))}

	for _, b := range books {
		name := entryName(b)
		// More than once if a book is titled like a name made here.
		for _, taken := l.byID[name]; taken; _, taken = l.byID[name] {
			name = fmt.Sprintf("%s (%d)", name, b.ID())
		}

		l.ids = append(l.ids, b.ID())
		l.names[b.ID()] = name
		l.byID[name] = b.ID()
	}

	return l
}

func titleListing(books []*library.Book) *listing {
	return newListing(books, func(b *library.Book) string { return naming.PathSafe(b.Title()) })
}

// listingDir is a directory of books. entries is called for every request, so
// the directory shows the library as it is.
type listingDir struct {
	vfile.Node

	src     *book.Source
	entries func() (*listing, error)
}

// newListingDir builds its listing from every book, once per change.
func newListingDir(src *book.Source, path string, list func([]*library.Book) *listing) *listingDir {
	return &listingDir{vfile.DirNode(path), src, func() (*listing, error) {
		s := src.Snapshot()
		return catalog.Derive(s, path, func() *listing { return list(s.Books) }), nil
	}}
}

func (d *listingDir) Walk(name string) (ninep.Node, error) {
	l, err := d.entries()
	if err != nil {
		return nil, err
	}

	id, ok := l.byID[name]
	if !ok {
		return nil, os.ErrNotExist
	}

	return d.book(id, name), nil
}

func (d *listingDir) List() ([]ninep.Node, error) {
	l, err := d.entries()
	if err != nil {
		return nil, err
	}

	nodes := make([]ninep.Node, len(l.ids))
	for i, id := range l.ids {
		nodes[i] = d.book(id, l.names[id])
	}

	return nodes, nil
}

// book follows the book's name through edits. A client can hold the directory
// after the book has left the listing, and it then keeps the name it had.
func (d *listingDir) book(id int64, name string) *book.Dir {
	return d.src.NewDir(id, d.Path, func() string {
		if l, err := d.entries(); err == nil && l.names[id] != "" {
			return l.names[id]
		}

		return name
	})
}

func newBooksDir(src *book.Source) *listingDir { return newListingDir(src, "/books", titleListing) }

func newByIDDir(src *book.Source) *listingDir {
	return newListingDir(src, "/by-id", func(books []*library.Book) *listing {
		var pad padWidth
		if len(books) > 0 {
			pad = padFor(books[len(books)-1].ID())
		}

		return newListing(books, func(b *library.Book) string {
			return fmt.Sprintf("%s. %s", pad.format(b.ID()), naming.PathSafe(b.Title()))
		})
	})
}
