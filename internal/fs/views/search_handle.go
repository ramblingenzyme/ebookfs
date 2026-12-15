package views

import (
	"strconv"
	"sync"
	"time"

	"github.com/ramblingenzyme/go9p/fs"
	"github.com/ramblingenzyme/go9p/proto"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/registry"
	"github.com/ramblingenzyme/ebookfs/internal/fs/textfmt"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// searchHandleDir is the subtree a client gets back from clone. Writing a query
// to it fills its results. view_search.go allocates and reclaims handles, and a
// handle reaches back there once, to remove itself on close.
type searchHandleDir struct {
	*fs.StaticDir
	id      int64
	results *searchResultsDir
	reg     *registry.BookRegistry
	search  *searchDir

	// mu guards the query metadata below; executeSearch writes it from ctl
	// clunk goroutines while ctl reads and the cleanup worker read it from
	// others.
	mu            sync.Mutex
	queryText     string
	lastQueryTime time.Time
}

func newSearchHandleDir(f *fs.FS, id int64, reg *registry.BookRegistry, search *searchDir) *searchHandleDir {
	idStr := strconv.FormatInt(id, 10)
	d := &searchHandleDir{
		StaticDir:     fs.NewStaticDir(newDirStat(f, idStr)),
		id:            id,
		reg:           reg,
		search:        search,
		lastQueryTime: time.Now(),
	}

	resultsStat := newDirStat(f, "results")
	d.results = newSearchResultsDir(resultsStat)
	vfile.AddChild(d.StaticDir, d.results)

	ctlStat := newStat(f, "ctl", 0o644)
	vfile.AddChild(d.StaticDir, newSearchCtlFile(ctlStat, d))

	return d
}

func (h *searchHandleDir) close() {
	h.search.removeHandle(h.id)
}

func (h *searchHandleDir) currentQueryText() string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.queryText
}

// lastQuery feeds the cleanup worker's TTL and eviction ordering. A handle
// that has run no query reports when it was created.
func (h *searchHandleDir) lastQuery() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.lastQueryTime
}

// executeSearch swaps the handle's predicate and rebuilds results/ through the
// registry's ResyncView. The predicate is the single membership authority:
// ResyncView replays every registered book through it and registry events
// evaluate it live, so both paths agree by construction.
//
// Query.Matches ignores Limit, so textfmt.ParseQuery has no syntax that sets it
// and must not grow one. A limited query would list more here than ctl
// selects, and ctl shares the parser, where a limited selection would mutate an
// arbitrary subset of the books the operator named. The swap, the clear and the repopulation are one step,
// serialized against registry Add/Remove/commit. No window leaves an event
// evaluated against the wrong query, and nothing mutates the listing unlocked.
func (h *searchHandleDir) executeSearch(q library.Query, queryText string) {
	h.mu.Lock()
	h.queryText = queryText
	h.lastQueryTime = time.Now()
	h.mu.Unlock()

	h.reg.ResyncView(h.results, func() {
		h.results.mu.Lock()
		h.results.matchesFn = q.Matches
		h.results.mu.Unlock()
		h.results.bookListDir.clear()
	})
}

// searchCtlFile takes a query, or "close" to tear the handle down.
type searchCtlFile struct {
	vfile.SnapshotFile
	writes vfile.WriteBuffer
	handle *searchHandleDir
}

func newSearchCtlFile(stat *proto.Stat, handle *searchHandleDir) *searchCtlFile {
	return &searchCtlFile{
		SnapshotFile: vfile.NewSnapshotFile(stat, func() ([]byte, error) {
			return []byte(handle.currentQueryText()), nil
		}),
		writes: vfile.NewWriteBuffer(4096),
		handle: handle,
	}
}

func (f *searchCtlFile) Write(fid uint64, offset uint64, data []byte) (uint32, error) {
	return f.writes.Write(fid, offset, data, nil)
}

func (f *searchCtlFile) Close(fid uint64) error {
	_ = f.SnapshotFile.Close(fid)

	return f.writes.CommitText(fid, func(s string) error {
		if s == "close" {
			f.handle.close()
			return nil
		}

		q, err := textfmt.ParseQuery(s)
		if err != nil {
			return err
		}

		f.handle.executeSearch(q, s)

		return nil
	})
}

// searchResultsDir is a bookListDir filtered by a predicate. It is a
// registry.BookView, so a book edited or deleted anywhere shows here at once.
type searchResultsDir struct {
	*bookListDir
	mu        sync.RWMutex
	matchesFn func(*library.Book) bool
}

func newSearchResultsDir(stat *proto.Stat) *searchResultsDir {
	return &searchResultsDir{
		bookListDir: newBookListDir(stat),
	}
}

func (d *searchResultsDir) Unmoved(old, updated *library.Book) bool {
	d.mu.RLock()
	fn := d.matchesFn
	d.mu.RUnlock()

	if fn == nil || !fn(old) {
		return fn == nil || !fn(updated)
	}

	return fn(updated) && d.bookListDir.Unmoved(old, updated)
}

func (d *searchResultsDir) Add(dir *book.BookDir) {
	d.mu.RLock()
	fn := d.matchesFn
	d.mu.RUnlock()

	if fn != nil && fn(dir.Book()) {
		d.bookListDir.Add(dir)
	}
}
