package fs

import (
	"os"
	"sync"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/fs/catalog"
	"github.com/ramblingenzyme/ebookfs/internal/fs/textfmt"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// searchHandle is the directory a client gets from clone. Writing a query to
// its ctl fills its results.
type searchHandle struct {
	vfile.Node

	search *searchDir

	mu            sync.Mutex
	query         *library.Query // nil until the first one
	queryText     string
	lastQueryTime time.Time

	// results answers query for the library as resultsAt has it. A new query
	// or a new snapshot makes it stale.
	results   *listing
	resultsAt *catalog.Snapshot
}

func newSearchHandle(d *searchDir, name string) *searchHandle {
	return &searchHandle{
		Node:          vfile.DirNode(d.Path + "/" + name),
		search:        d,
		lastQueryTime: time.Now(),
	}
}

func (h *searchHandle) Walk(name string) (ninep.Node, error) {
	switch name {
	case "ctl":
		return newSearchCtl(h), nil
	case "results":
		return h.resultsDir(), nil
	}

	return nil, os.ErrNotExist
}

func (h *searchHandle) List() ([]ninep.Node, error) {
	return []ninep.Node{newSearchCtl(h), h.resultsDir()}, nil
}

func (h *searchHandle) resultsDir() *listingDir {
	return &listingDir{vfile.DirNode(h.Path + "/results"), h.search.src, h.runQuery}
}

// runQuery searches once per query and change to the library, since listing
// the results asks for them once per book.
//
// ParseQuery has no syntax for a limit and must not grow one. ctl shares it,
// and a limited selection there would edit an arbitrary subset of the books the
// operator named.
func (h *searchHandle) runQuery() (*listing, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.query == nil {
		return &listing{}, nil
	}

	// Taken before the search, so a change during it makes the results stale.
	now := h.search.src.Snapshot()
	if h.results != nil && h.resultsAt == now {
		return h.results, nil
	}

	books, err := h.search.lib.Search(*h.query)
	if err != nil {
		return nil, err
	}

	h.results, h.resultsAt = titleListing(books), now

	return h.results, nil
}

func (h *searchHandle) setQuery(q library.Query, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.query, h.queryText, h.lastQueryTime = &q, text, time.Now()
	h.results = nil
}

func (h *searchHandle) currentQueryText() string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.queryText
}

// lastQuery feeds the cleanup worker's TTL and eviction ordering. A handle
// that has run no query reports when it was created.
func (h *searchHandle) lastQuery() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.lastQueryTime
}

// newSearchCtl takes a query, or "close" to remove the handle.
func newSearchCtl(h *searchHandle) *vfile.Command {
	return vfile.NewCommand(h.Path+"/ctl", h.currentQueryText, func(line string) error {
		if line == "close" {
			h.search.removeHandle(h.Name())
			return nil
		}

		q, err := textfmt.ParseQuery(line)
		if err != nil {
			return err
		}

		h.setQuery(q, line)

		return nil
	})
}
