package fs

import (
	"maps"
	"os"
	"slices"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/catalog"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/naming"
	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// groupingDir is a by-x directory, which holds one listing per key its books
// yield. A group exists while a book is in it.
type groupingDir struct {
	vfile.Node

	src *book.Source
	// keys returns values as the book holds them. groups makes them safe as
	// names.
	keys func(*library.Book) []string
	list func([]*library.Book) *listing
}

func newGroupingDir(src *book.Source, path string, keys func(*library.Book) []string, list func([]*library.Book) *listing) *groupingDir {
	return &groupingDir{vfile.DirNode(path), src, keys, list}
}

func (d *groupingDir) Walk(name string) (ninep.Node, error) {
	if _, ok := d.groups(d.src.Snapshot())[name]; !ok {
		return nil, os.ErrNotExist
	}

	return d.group(name), nil
}

func (d *groupingDir) List() ([]ninep.Node, error) {
	names := slices.Sorted(maps.Keys(d.groups(d.src.Snapshot())))
	nodes := make([]ninep.Node, len(names))

	for i, name := range names {
		nodes[i] = d.group(name)
	}

	return nodes, nil
}

func (d *groupingDir) groups(s *catalog.Snapshot) map[string][]*library.Book {
	return catalog.Derive(s, d.Path, func() map[string][]*library.Book {
		groups := make(map[string][]*library.Book)

		for _, b := range s.Books {
			for _, key := range d.keys(b) {
				name := naming.PathSafe(key)
				// Two of a book's keys can make one name, as "a/b" and "a-b" do.
				if g := groups[name]; len(g) == 0 || g[len(g)-1] != b {
					groups[name] = append(g, b)
				}
			}
		}

		return groups
	})
}

func (d *groupingDir) group(name string) *listingDir {
	path := d.Path + "/" + name

	return &listingDir{vfile.DirNode(path), d.src, func() (*listing, error) {
		s := d.src.Snapshot()
		return catalog.Derive(s, path, func() *listing { return d.list(d.groups(s)[name]) }), nil
	}}
}

// nameableKeys drops the values naming.CanName refuses, which the library
// stores as they are. Listed, each would share PathSafe's placeholder with
// every other such value, or name an entry a shell cannot. The book stays
// reachable through books/, by-id/ and search.
func nameableKeys(values []string) []string {
	keys := make([]string, 0, len(values))
	for _, v := range values {
		if naming.CanName(v) {
			keys = append(keys, v)
		}
	}

	return keys
}

func newByAuthorDir(src *book.Source) *groupingDir {
	return newGroupingDir(src, "/by-author", authorKeys, titleListing)
}

func authorKeys(b *library.Book) []string {
	authors := b.Authors()
	names := make([]string, len(authors))

	for i, a := range authors {
		names[i] = a.Name
	}

	return nameableKeys(names)
}

func newByTagDir(src *book.Source) *groupingDir {
	return newGroupingDir(src, "/by-tag", func(b *library.Book) []string { return nameableKeys(b.Tags()) }, titleListing)
}

func newBySubjectsDir(src *book.Source) *groupingDir {
	return newGroupingDir(src, "/by-subjects", func(b *library.Book) []string { return nameableKeys(b.Subjects()) }, titleListing)
}

func newByStatusDir(src *book.Source) *groupingDir {
	return newGroupingDir(src, "/by-status", func(b *library.Book) []string { return []string{b.Status()} }, titleListing)
}
