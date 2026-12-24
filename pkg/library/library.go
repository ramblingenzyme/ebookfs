package library

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/index"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/store"
)

// Library is the backend facade: the store, the index, and the locks that keep
// them agreeing. Construct it with Open.
//
// Its methods are safe for concurrent use. A returned *Book is a snapshot the
// library never mutates. Every other call names a book by id and reads its
// current state, so a caller never passes a stale snapshot back. Update and
// Delete are an atomic read-modify-write under a per-book lock, so callers
// cannot revert each other. Edit is Update with the Edits fixed in advance.
type Library struct {
	store     *store.Store
	index     *index.Index
	formats   *formats.Registry
	stateDir  string
	inboxTemp string

	// lockFile is held open for the library's lifetime; closing it releases
	// the flock that excludes a second instance from the same root.
	lockFile *os.File

	// bookMu serializes Edit and Delete on one book, so a cover rewrite cannot
	// interleave with an edit moving the book directory.
	bookMu keyedMutex

	// ingestMu serializes ingest from the duplicate check to the index write,
	// so two uploads of one new book cannot both pass the check.
	ingestMu sync.Mutex

	// mutateMu excludes Reindex from every other mutation, since it moves
	// directories that no per-book lock covers. Mutations and ingest hold it
	// for reading, Reindex for writing. Always taken before bookMu and
	// ingestMu.
	mutateMu sync.RWMutex

	hooks hookSet
}

// Close keeps the lock until the index closes, since closing it still writes
// to the database (PRAGMA optimize, the final WAL checkpoint).
func (l *Library) Close() error {
	err := l.index.Close()
	if l.lockFile != nil {
		l.lockFile.Close()
	}

	return err
}

func (l *Library) Search(q Query) ([]*Book, error) {
	books, err := l.index.Search(q)
	if err != nil {
		return nil, err
	}

	result := make([]*Book, len(books))
	for i, b := range books {
		result[i] = book.NewImmutableBook(b)
	}

	return result, nil
}

func (l *Library) Stats() (*Stats, error) {
	return l.index.Stats()
}

// Authors returns each author with a book count, ordered by sort name.
func (l *Library) Authors() ([]Facet, error) { return l.index.ListAuthors() }

// Series returns each series with a book count, ordered by name.
func (l *Library) Series() ([]Facet, error) { return l.index.ListSeries() }

// Tags returns each tag with a book count, ordered by name.
func (l *Library) Tags() ([]Facet, error) { return l.index.ListTags() }

// Get wraps ErrBookNotFound when the index does not hold the book.
func (l *Library) Get(id int64) (*Book, error) {
	b, err := l.get(id)
	if err != nil {
		return nil, err
	}

	return book.NewImmutableBook(b), nil
}

// get reads the book's current state from the index. Edit and Delete call it
// under the per-book lock, so they build on the state they then write.
func (l *Library) get(id int64) (*book.Book, error) {
	b, err := l.index.Get(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("book %d: %w", id, ErrBookNotFound)
	}

	if err != nil {
		return nil, fmt.Errorf("book %d: %w", id, err)
	}

	return b, nil
}

// OptionalFields returns the fields f writes beyond those every format does. An
// edit that sets any other optional field is refused.
func (l *Library) OptionalFields(f Format) ([]Field, error) {
	impl, err := l.formats.ByFormat(f)
	if err != nil {
		return nil, err
	}

	return impl.OptionalFields(), nil
}

func (l *Library) Content(id int64) (Reader, error) {
	b, err := l.get(id)
	if err != nil {
		return nil, err
	}

	f, err := l.formats.ByFormat(b.Format)
	if err != nil {
		return nil, err
	}

	return f.Open(l.store.AbsPath(b.Path), b.CoverPath)
}

// Edit applies e and returns the updated book. A title or author change moves
// the book directory.
//
// Edits computed from a Book read earlier can revert a change made since, such
// as a tag list rebuilt from a stale snapshot. Update computes them under the
// lock instead.
func (l *Library) Edit(id int64, e Edits) (*Book, error) {
	b, _, err := l.Update(id, func(*Book) *Edits { return &e })
	return b, err
}

// Update calls fn with the book's current state under the per-book lock and
// applies the Edits it returns, as Edit does. A nil from fn writes nothing,
// fires no hook, and returns the current book with changed false.
//
// fn must not call back into the library. Edit, Delete and WithSidecars on the
// same book deadlock.
func (l *Library) Update(id int64, fn func(*Book) *Edits) (b *Book, changed bool, err error) {
	unlock := l.lockBook(id)
	defer unlock()

	current, err := l.get(id)
	if err != nil {
		return nil, false, err
	}

	snapshot := book.NewImmutableBook(current)
	ep := fn(snapshot)

	if ep == nil {
		return snapshot, false, nil
	}

	impl, err := l.formats.ByFormat(current.Format)
	if err != nil {
		return nil, false, err
	}

	// Rewrite does not validate, and a meta-only edit never reaches it.
	e := ep.Normalized()
	if v := formats.Validate(impl, e, current); v != nil {
		return nil, false, v
	}

	op, err := l.index.MarkPending()
	if err != nil {
		return nil, false, err
	}

	meta := applyMeta(current.Meta, e)

	bib, err := formats.Rewrite(impl, l.store.AbsPath(current.Path), current, e)
	if err != nil {
		op.Cancel()
		slog.Error("edit: rewrite failed", "book_id", current.Meta.ID, "title", current.Title, "error", err)

		return nil, false, err
	}

	location := l.store.Layout(impl.Filing(bib), meta.ID, current.Format)

	meta, mt, err := l.store.Update(current.File, location, meta)
	if err != nil {
		slog.Error("edit: update failed", "book_id", current.Meta.ID, "title", current.Title, "error", err)
		return nil, false, err
	}

	updated := bookFromBib(*bib, meta, location, mt)
	if err := op.Put(updated, impl.Identity(bib), mt); err != nil {
		return nil, false, err
	}

	immutable := book.NewImmutableBook(updated)
	l.hooks.onEdited(l, immutable, location)

	return immutable, true, nil
}

func (l *Library) Delete(id int64) error {
	unlock := l.lockBook(id)
	defer unlock()

	b, err := l.get(id)
	if err != nil {
		return err
	}

	l.hooks.onDeleting(l, book.NewImmutableBook(b), b.File)

	op, err := l.index.MarkPending()
	if err != nil {
		return err
	}
	// Store first: a leftover index row is healed by reindex.
	err = l.store.Delete(b.File)
	if err != nil {
		slog.Error("delete: store delete failed", "book_id", id, "title", b.Title, "error", err)
		return err
	}

	if err := op.Delete(id); err != nil {
		slog.Error("delete: index delete failed", "book_id", id, "title", b.Title, "error", err)
		return err
	}

	slog.Info("delete: book removed", "book_id", id, "title", b.Title)

	l.hooks.onDeleted(id)

	return nil
}

// Reindex rebuilds the index from the store. A book that cannot be read is
// logged and skipped rather than failing the rebuild.
func (l *Library) Reindex() error {
	l.mutateMu.Lock()
	defer l.mutateMu.Unlock()

	return reconcile(l.store, l.index, l.formats, true)
}

// lockBook takes mutateMu for reading as well as the book's lock, so a caller
// already holding mutateMu must not call it.
func (l *Library) lockBook(id int64) (unlock func()) {
	l.mutateMu.RLock()
	mu := l.bookMu.For(id)
	mu.Lock()

	return func() {
		mu.Unlock()
		l.mutateMu.RUnlock()
	}
}

// applyMeta stamps the modified time and leaves a nil field alone. The result
// shares nothing with its arguments: m is copied by value, but Tags is cloned,
// since the caller still holds both Meta and Edits.
func applyMeta(m book.Meta, e Edits) book.Meta {
	if e.Status != nil {
		m.Status = *e.Status
	}

	if e.Rating != nil {
		m.Rating = *e.Rating
	}

	if e.Tags != nil {
		m.Tags = *e.Tags
	}

	m.Tags = slices.Clone(m.Tags)
	m.DateModified = time.Now()

	return m
}

func bookFromBib(bib book.Bib, meta book.Meta, f book.File, obs book.PathInfo) *book.Book {
	b := book.NewBook(bib, meta, f)
	b.Size = obs.Size

	return b
}

// WithSidecars calls fn with an os.Root scoped to the book's .sidecar/
// directory. The per-book lock is held while fn runs, so Edit and Delete block
// until it returns. The Root is closed after fn returns.
//
// The caller should not escape file handles from the callback: on Linux the
// Root tracks the directory via fd, so escaped handles remain valid after a
// rename, but the lock is released and the handle may observe a stale state.
func (l *Library) WithSidecars(id int64, fn func(*os.Root) error) error {
	unlock := l.lockBook(id)
	defer unlock()

	b, err := l.get(id)
	if err != nil {
		return err
	}

	root, err := l.store.OpenSidecars(b.File)
	if err != nil {
		return err
	}
	defer root.Close()

	return fn(root)
}

// ReadSidecar reads a sidecar file. The per-book lock is held for the read.
func (l *Library) ReadSidecar(id int64, name string) ([]byte, error) {
	var data []byte

	err := l.WithSidecars(id, func(root *os.Root) error {
		var err error

		data, err = root.ReadFile(name)

		return err
	})

	return data, err
}

// WriteSidecar writes a sidecar file atomically (temp file, fsync, rename). The
// per-book lock is held for the write.
func (l *Library) WriteSidecar(id int64, name string, data []byte) error {
	return l.WithSidecars(id, func(root *os.Root) error {
		return WriteSidecarFile(root, name, data)
	})
}

// WriteSidecarFile is WriteSidecar for a caller that already holds the per-book
// lock, inside WithSidecars or a Hook event. WriteSidecar deadlocks there.
func WriteSidecarFile(sidecars *os.Root, name string, data []byte) error {
	return atomicfs.WriteRoot(sidecars, name, data)
}
