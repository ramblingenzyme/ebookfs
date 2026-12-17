package library_test

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"modernc.org/sqlite"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/index"
)

var errInjected = errors.New("injected fault")

// budget counts the database and filesystem calls left before one fails. Only
// the call that takes it to -1 fails, so the fault is transient, as a busy
// lock would be. With persistent set, every later call fails too, as on a full
// disk, so the cleanup after the first failure fails as well.
var (
	budget     atomic.Int64
	persistent atomic.Bool
)

// prepared counts the times each statement text has been prepared in this run
// of the scenario, for tripRepeat.
var (
	preparedMu sync.Mutex
	prepared   = map[string]int{}
)

func init() {
	budget.Store(math.MaxInt64)
	sql.Register("sqlite-faults", faultDriver{})
}

func trip() error {
	if n := budget.Add(-1); n == -1 || n < 0 && persistent.Load() {
		return errInjected
	}

	return nil
}

// tripRepeat is trip for the nth call at a site that repeats, such as a
// statement run once per book or a result's rows. Only the first two count
// toward the budget, since a fault at the third takes the same error path as
// one at the second. Past a persistent fault, every call still fails.
func tripRepeat(n int) error {
	if n <= 2 {
		return trip()
	}

	if budget.Load() < 0 && persistent.Load() {
		return errInjected
	}

	return nil
}

// faultDriver hides the optional context interfaces of the SQLite driver, so
// database/sql sends every statement through Prepare, where trip can fail it.
// It also moves the index into SQLite's memdb VFS. The test must hold the
// index for any memdb it opens, since a memdb vanishes with its last
// connection.
type faultDriver struct{}

func (faultDriver) Open(name string) (driver.Conn, error) {
	if err := trip(); err != nil {
		return nil, err
	}

	path, query, _ := strings.Cut(name, "?")
	c, err := (&sqlite.Driver{}).Open(memdb(path) + "&" + query)

	return faultConn{c}, err
}

func memdb(path string) string {
	return "file:/" + strings.TrimPrefix(path, "/") + "?vfs=memdb"
}

// holdIndex keeps the memdb for path alive until the test ends, starting it as
// a copy of from's when from is not "".
func holdIndex(t *testing.T, path, from string) {
	t.Helper()

	db, err := sql.Open("sqlite", memdb(path))
	epubtest.Must(t, err)

	epubtest.Must(t, db.Ping())
	t.Cleanup(func() { db.Close() })

	if from != "" {
		src, err := sql.Open("sqlite", memdb(from))
		epubtest.Must(t, err)

		_, err = src.Exec("VACUUM INTO ?", memdb(path))
		src.Close()
		epubtest.Must(t, err)
	}
}

type faultConn struct{ driver.Conn }

func (c faultConn) Prepare(query string) (driver.Stmt, error) {
	preparedMu.Lock()
	prepared[query]++
	n := prepared[query]
	preparedMu.Unlock()

	if err := tripRepeat(n); err != nil {
		return nil, err
	}

	st, err := c.Conn.Prepare(query)

	return faultStmt{st}, err
}

// faultStmt fails a query midway through its rows, after it has started.
type faultStmt struct{ driver.Stmt }

func (s faultStmt) Query(args []driver.Value) (driver.Rows, error) {
	rows, err := s.Stmt.Query(args) //nolint:staticcheck // the wrapper hides QueryContext on purpose

	return &faultRows{Rows: rows}, err
}

type faultRows struct {
	driver.Rows
	n int
}

func (r *faultRows) Next(dest []driver.Value) error {
	r.n++

	if err := tripRepeat(r.n); err != nil {
		return err
	}

	return r.Rows.Next(dest)
}

func (c faultConn) Begin() (driver.Tx, error) {
	if err := trip(); err != nil {
		return nil, err
	}

	tx, err := c.Conn.Begin() //nolint:staticcheck // the wrapper hides BeginTx on purpose

	return faultTx{tx}, err
}

type faultTx struct{ driver.Tx }

func (t faultTx) Commit() error {
	if err := trip(); err != nil {
		_ = t.Rollback()
		return err
	}

	return t.Tx.Commit()
}

// Every write must survive a fault at any one of its database or filesystem
// calls, transient or persistent. Whatever failed, the next open must list
// exactly the books on disk, under the titles their files hold
// (adrs/0002-filesystem-as-source-of-truth.md), and the files must keep every
// write that reported success.
//
// Each operation starts from its own copy of a prepared library, and its sweep
// is bounded by the calls a fault-free run makes. A fault point then costs one
// operation, not a replay of every call before it. Calls that repeat a
// statement or a row count only twice (see tripRepeat).
func TestInjectedFaultsLoseNothing(t *testing.T) {
	if testing.Short() {
		t.Skip("fault sweep runs every operation hundreds of times; run without -short")
	}

	index.Driver, atomicfs.Fault = "sqlite-faults", trip
	defer func() { index.Driver, atomicfs.Fault = "sqlite", nil }()

	// Each reindex logs, and thousands of lines would bury a failure.
	defer slog.SetDefault(slog.Default())

	slog.SetDefault(slog.New(slog.DiscardHandler))

	template := t.TempDir()
	holdIndex(t, config(template).IndexPath, "")

	l, err := library.Open(config(template))
	epubtest.Must(t, err)

	kept := mustIngest(t, l, epubtest.Simple("Kept", "A"))
	gone := mustIngest(t, l, epubtest.Simple("Gone", "B"))
	l.Close()

	remove := func(l *library.Library, o *outcome) { o.deleted = l.Delete(gone.ID()) == nil }

	for _, op := range []struct {
		name  string
		empty bool // start from an empty directory, not the template
		run   func(*library.Library, *outcome)
	}{
		{"first open", true, nil},
		{"reopen", false, nil},
		{"ingest", false, func(l *library.Library, o *outcome) {
			o.added, _ = ingest(l, epubtest.Bytes(epubtest.Simple("Added", "C"), nil))
		}},
		{"delete", false, remove},
		{"sidecar", false, func(l *library.Library, o *outcome) {
			o.sidecar = l.WriteSidecar(kept.ID(), "note", []byte("x")) == nil
		}},
		{"reindex", false, func(l *library.Library, _ *outcome) { _ = l.Reindex() }},
		// The edit's calls come first, so this sweep covers a fault in the edit
		// too. A failed edit can leave work for the delete to finish or undo.
		{"edit then delete", false, func(l *library.Library, o *outcome) {
			_, err := l.Edit(kept.ID(), library.Edits{Title: new("Moved"), Series: new("S"), Tags: &[]string{"t"}, Status: new(library.StatusRead)})
			o.edited = err == nil
			remove(l, o)
		}},
	} {
		t.Run(op.name, func(t *testing.T) {
			from := template
			if op.empty {
				from = ""
			}

			// A fault-free run counts the calls a sweep has to cover.
			calls := faultRun(t, from, op.run, kept, gone, math.MaxInt64)
			t.Logf("%d calls", calls)

			for _, p := range []bool{false, true} {
				persistent.Store(p)

				t.Run(map[bool]string{false: "transient", true: "persistent"}[p], func(t *testing.T) {
					for n := range calls {
						faultRun(t, from, op.run, kept, gone, n)
					}
				})
			}

			persistent.Store(false)
		})
	}
}

// faultRun copies from, or starts empty when from is "", opens the library and
// runs op with the nth counted call failing, then checks what is left. It
// returns how many calls the run counted.
func faultRun(t *testing.T, from string, op func(*library.Library, *outcome), kept, gone *library.Book, n int64) int64 {
	t.Helper()

	dir := t.TempDir()
	if from != "" {
		copyLibrary(t, from, dir)
		holdIndex(t, config(dir).IndexPath, config(from).IndexPath)
	} else {
		holdIndex(t, config(dir).IndexPath, "")
	}

	o := outcome{kept: kept, gone: gone}
	if from == "" {
		o.kept, o.gone = nil, nil
	}

	clear(prepared)
	budget.Store(math.MaxInt64)

	// Only the first open, which builds the index, runs under the fault.
	if op != nil {
		l, err := library.Open(config(dir))
		epubtest.Must(t, err)

		clear(prepared)
		budget.Store(n)
		op(l, &o)
		l.Close()
	} else {
		budget.Store(n)

		if l, err := library.Open(config(dir)); err == nil {
			l.Close()
		}
	}

	counted := n - budget.Load()
	budget.Store(math.MaxInt64)

	l := open(t, dir)
	listed, _ := l.Search(library.Query{})
	onDisk, _ := filepath.Glob(filepath.Join(config(dir).Root, "*", "*", "*.epub"))

	var paths []string

	for _, b := range listed {
		p := filepath.Join(config(dir).Root, b.Path())
		paths = append(paths, p)

		if e, err := epub.Open(p); err != nil || e.Title != b.Title() {
			t.Fatalf("fault at call %d: index has %q, file %v", n, b.Title(), err)
		} else {
			e.Close()
		}
	}

	slices.Sort(paths)

	if !slices.Equal(paths, onDisk) {
		t.Fatalf("fault at call %d: index lists %v, disk holds %v", n, paths, onDisk)
	}

	epubtest.Must(t, l.Reindex())

	if err := o.check(l); err != nil {
		t.Fatalf("fault at call %d: %v", n, err)
	}

	return counted
}

// copyLibrary copies a closed library with each file's mtime, since a changed
// mtime is drift and the next open would reindex.
func copyLibrary(t *testing.T, src, dst string) {
	t.Helper()

	epubtest.Must(t, filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)

		info, err := d.Info()
		if err != nil {
			return err
		}

		if d.IsDir() {
			return os.MkdirAll(to, info.Mode().Perm())
		}

		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}

		if err := os.WriteFile(to, data, info.Mode().Perm()); err != nil {
			return err
		}

		return os.Chtimes(to, info.ModTime(), info.ModTime())
	}))
}

// outcome records the books an operation starts with and which of its writes
// reported success.
type outcome struct {
	kept, gone      *library.Book // nil when the library starts empty
	added           *library.Book // nil unless an ingest succeeded
	edited, deleted bool
	sidecar         bool
}

// check holds l, freshly reindexed from the files, to the writes o saw succeed.
// A failed edit may still leave the new title, since the epub is rewritten
// before its directory moves. A failed delete may still have removed the book,
// for the reason Library.Delete gives.
func (o outcome) check(l *library.Library) error {
	if o.kept != nil {
		b, err := l.Get(o.kept.ID())
		if err != nil {
			return fmt.Errorf("book lost: %w", err)
		}

		if t := b.Title(); t != "Moved" && (o.edited || t != "Kept") {
			return fmt.Errorf("title %q after edit succeeded %v", t, o.edited)
		}

		if o.edited && (!slices.Equal(b.Tags(), []string{"t"}) || b.Status() != library.StatusRead || b.Series() == nil || b.Series().Name != "S") {
			return fmt.Errorf("edit reported success but left tags %q, status %q, series %v", b.Tags(), b.Status(), b.Series())
		}

		if data, err := l.ReadSidecar(o.kept.ID(), "note"); o.sidecar && (err != nil || string(data) != "x") {
			return fmt.Errorf("sidecar write reported success but reads %q, %w", data, err)
		}
	}

	if o.deleted {
		if _, err := l.Get(o.gone.ID()); err == nil {
			return errors.New("deleted book came back")
		}
	}

	if o.added != nil {
		if b, err := l.Get(o.added.ID()); err != nil || b.Title() != "Added" {
			return fmt.Errorf("ingested book lost: %w", err)
		}
	}

	return nil
}

// adrs/0002-filesystem-as-source-of-truth.md: neither a read-only tree nor a
// broken index loses a book. Each operation fails cleanly, and the index is
// rebuilt from the files.
func TestFaultsLoseNothing(t *testing.T) {
	dir := t.TempDir()
	cfg := config(dir)
	l := open(t, dir)
	a := mustIngest(t, l, epubtest.Simple("Kept", "A"))
	mustIngest(t, l, epubtest.Simple("Also", "B"))

	ops := map[string]func() error{
		"ingest":  func() error { return errOf(ingest(l, epubtest.Bytes(epubtest.Simple("New", "C"), nil))) },
		"edit":    func() error { return errOf(l.Edit(a.ID(), library.Edits{Title: new("Moved"), Tags: &[]string{"t"}})) },
		"delete":  func() error { return l.Delete(a.ID()) },
		"sidecar": func() error { return l.WriteSidecar(a.ID(), "note", []byte("x")) },
	}

	chmod := func(mode os.FileMode) {
		for _, d := range []string{cfg.Root, filepath.Join(cfg.Root, a.Dir()), cfg.InboxTemp} {
			epubtest.Must(t, os.Chmod(d, mode))
		}
	}

	if epubtest.EnforcesPermissions(t) {
		chmod(0o555)

		for name, op := range ops {
			if op() == nil {
				t.Errorf("%s succeeded on a read-only tree", name)
			}
		}

		chmod(0o755)
	}

	db, err := sql.Open("sqlite", cfg.IndexPath)
	epubtest.Must(t, err)

	epubtest.Must(t, errOf(db.Exec("DROP TABLE book_fields; DROP TABLE book_authors; DROP TABLE books")))

	ops["get"] = func() error { return errOf(l.Get(a.ID())) }
	ops["search"] = func() error { return errOf(l.Search(library.Query{})) }
	ops["stats"] = func() error { return errOf(l.Stats()) }
	ops["authors"] = func() error { return errOf(l.Authors()) }
	ops["content"] = func() error { return errOf(l.Content(a.ID())) }

	for name, op := range ops {
		if op() == nil {
			t.Errorf("%s succeeded with the index broken", name)
		}
	}

	db.Close()

	epubtest.Must(t, l.Reindex())

	if all, _ := l.Search(library.Query{}); len(all) != 2 {
		t.Errorf("%d books after the rebuild", len(all))
	}
}

// A title edit whose directory is already taken, by a stray directory the
// index does not know, fails and leaves the stray alone. The epub was already
// rewritten, so the next open follows it
// (adrs/0002-filesystem-as-source-of-truth.md).
func TestEditRefusesTakenDirectory(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	b := mustIngest(t, l, epubtest.Simple("Kept", "A"))

	stray := filepath.Join(config(dir).Root, "A", fmt.Sprintf("Moved (%d)", b.ID()))
	epubtest.Must(t, os.MkdirAll(stray, 0o755))
	epubtest.Write(t, filepath.Join(stray, "note"), []byte("mine"))

	if _, err := l.Edit(b.ID(), library.Edits{Title: new("Moved")}); err == nil {
		t.Fatal("edit moved into a taken directory")
	}

	if entries, _ := os.ReadDir(stray); len(entries) != 1 {
		t.Errorf("stray directory holds %v", entries)
	}

	l.Close()
	l = open(t, dir)

	got, err := l.Get(b.ID())
	epubtest.Must(t, err)

	e, err := epub.Open(filepath.Join(config(dir).Root, got.Path()))
	epubtest.Must(t, err)
	e.Close()

	if got.Title() != e.Title {
		t.Errorf("index %q, file %q", got.Title(), e.Title)
	}
}

// An author edit into an author directory the library cannot search fails
// before anything moves, and the next open still agrees with the file.
func TestEditRefusesUnsearchableDirectory(t *testing.T) {
	if !epubtest.EnforcesPermissions(t) {
		t.SkipNow()
	}

	dir := t.TempDir()
	l := open(t, dir)
	b := mustIngest(t, l, epubtest.Simple("Kept", "A"))
	mustIngest(t, l, epubtest.Simple("Other", "B"))

	locked := filepath.Join(config(dir).Root, "B")
	epubtest.Must(t, os.Chmod(locked, 0o600))

	defer os.Chmod(locked, 0o755) //nolint:errcheck // best effort, so TempDir can clean up

	if _, err := l.Edit(b.ID(), library.Edits{Authors: &[]library.Author{{Name: "B"}}}); err == nil {
		t.Fatal("edit moved into an unsearchable directory")
	}

	epubtest.Must(t, os.Chmod(locked, 0o755))
	l.Close()
	l = open(t, dir)

	got, err := l.Get(b.ID())
	epubtest.Must(t, err)

	e, err := epub.Open(filepath.Join(config(dir).Root, got.Path()))
	epubtest.Must(t, err)
	e.Close()

	if len(e.Authors) != 1 || got.Authors()[0].Name != e.Authors[0].Name {
		t.Errorf("index %v, file %v", got.Authors(), e.Authors)
	}
}
