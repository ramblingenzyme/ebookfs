// Package catalog keeps the library's books in memory for the 9P listings. An
// entry's name depends on the other books beside it, so without this every walk
// would read the whole index.
package catalog

import (
	"maps"
	"os"
	"slices"
	"sync"

	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// Entry pairs a book with its version, which starts at 1 and rises with each
// edit.
type Entry struct {
	*library.Book
	Version uint32
}

// Catalog is a library.Hook that follows the library's books.
type Catalog struct {
	library.HookBase

	mu       sync.Mutex
	books    map[int64]Entry
	snapshot *Snapshot // nil when books has changed since the last one
}

func New() *Catalog { return &Catalog{books: make(map[int64]Entry)} }

// Load adds the books the library held before the catalog was hooked to it. A
// book an event has already delivered is newer, and stays.
func (c *Catalog) Load(books []*library.Book) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, b := range books {
		if _, ok := c.books[b.ID()]; !ok {
			c.put(b)
		}
	}
}

func (c *Catalog) OnIngested(b *library.Book, _ *os.Root, _ func() (library.Reader, error)) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.put(b)
}

func (c *Catalog) OnEdited(b *library.Book, _ *os.Root, _ func() (library.Reader, error)) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.put(b)
}

func (c *Catalog) OnDeleted(id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.books, id)
	c.snapshot = nil
}

func (c *Catalog) put(b *library.Book) {
	c.books[b.ID()] = Entry{b, c.books[b.ID()].Version + 1}
	c.snapshot = nil
}

// Get returns os.ErrNotExist for a book that has been deleted.
func (c *Catalog) Get(id int64) (Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	e, ok := c.books[id]
	if !ok {
		return Entry{}, os.ErrNotExist
	}

	return e, nil
}

// Snapshot returns the books as they are now. Calls with no change between
// them return the same Snapshot.
func (c *Catalog) Snapshot() *Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.snapshot == nil {
		s := &Snapshot{derived: make(map[string]func() any)}
		for _, id := range slices.Sorted(maps.Keys(c.books)) {
			s.Books = append(s.Books, c.books[id].Book)
		}

		c.snapshot = s
	}

	return c.snapshot
}

// Snapshot is the library at one moment, and never changes.
type Snapshot struct {
	Books []*library.Book // by id

	mu      sync.Mutex
	derived map[string]func() any
}

// Derive returns build's result, which it computes once per snapshot and key.
// build may call Derive with another key.
func Derive[T any](s *Snapshot, key string, build func() T) T {
	s.mu.Lock()

	get, ok := s.derived[key]
	if !ok {
		get = sync.OnceValue(func() any { return build() })
		s.derived[key] = get
	}
	s.mu.Unlock()

	return get().(T)
}
