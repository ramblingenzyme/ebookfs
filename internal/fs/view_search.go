package fs

import (
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type searcher interface {
	Search(library.Query) ([]*library.Book, error)
}

// searchDir is the search/ root: a clone file and one subdirectory per live
// handle. ttl and maxHandles bound how many abandoned handles pile up, and a
// cleanup worker applies them. Zero for both leaves no worker running.
type searchDir struct {
	vfile.Node

	src *book.Source
	lib searcher

	mu          sync.Mutex
	handles     map[string]*searchHandle // by name
	allocated   int
	ttl         time.Duration
	maxHandles  int
	cleanupDone chan struct{}
	closeOnce   sync.Once
}

func newSearchDir(src *book.Source, lib searcher, ttl time.Duration, maxHandles int) *searchDir {
	d := &searchDir{
		Node:        vfile.DirNode("/search"),
		src:         src,
		lib:         lib,
		handles:     make(map[string]*searchHandle),
		ttl:         ttl,
		maxHandles:  maxHandles,
		cleanupDone: make(chan struct{}),
	}

	if ttl > 0 || maxHandles > 0 {
		go d.cleanupLoop()
	}

	return d
}

func (d *searchDir) Walk(name string) (ninep.Node, error) {
	if name == "clone" {
		return newCloneFile(d), nil
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if h, ok := d.handles[name]; ok {
		return h, nil
	}

	return nil, os.ErrNotExist
}

func (d *searchDir) List() ([]ninep.Node, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	nodes := []ninep.Node{newCloneFile(d)}
	for _, h := range d.handles {
		nodes = append(nodes, h)
	}

	return nodes, nil
}

func (d *searchDir) allocateHandle() *searchHandle {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.cleanupLocked(1)

	d.allocated++
	h := newSearchHandle(d, strconv.Itoa(d.allocated))
	d.handles[h.Name()] = h

	return h
}

func (d *searchDir) removeHandle(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	delete(d.handles, name)
}

// cleanupLocked reclaims handles: first any idle longer than the TTL, then the
// least recently queried until maxHandles-headroom remain. headroom is how many
// handles the caller is about to add. allocateHandle passes 1 so the handle it
// then inserts still fits under the cap, while the periodic sweep, which adds
// nothing, passes 0. Counting only what is already in the map would leave the
// cap admitting maxHandles+1.
func (d *searchDir) cleanupLocked(headroom int) {
	now := time.Now()

	if d.ttl > 0 {
		maps.DeleteFunc(d.handles, func(_ string, h *searchHandle) bool {
			return now.Sub(h.lastQuery()) > d.ttl
		})
	}

	if d.maxHandles > 0 && len(d.handles)+headroom > d.maxHandles {
		sorted := slices.SortedFunc(maps.Values(d.handles), func(a, b *searchHandle) int {
			return a.lastQuery().Compare(b.lastQuery())
		})
		for _, h := range sorted[:len(sorted)+headroom-d.maxHandles] {
			delete(d.handles, h.Name())
		}
	}
}

func (d *searchDir) Close() {
	d.closeOnce.Do(func() { close(d.cleanupDone) })
}

// cleanupLoop sweeps expired handles until Close. Nothing synchronises its
// startup, so a short test may exit before it runs: coverage swings between 0%
// and 62.5%, and any gate over this package has to serialize (-p 1). The ticker
// arm never runs under test, since five minutes outlives every run.
func (d *searchDir) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			d.mu.Lock()
			d.cleanupLocked(0)
			d.mu.Unlock()
		case <-d.cleanupDone:
			return
		}
	}
}

// cloneFile allocates a search handle on the first read of each open, and reads
// as its name. The handle outlives the open.
type cloneFile struct {
	vfile.Node

	search *searchDir
}

func newCloneFile(d *searchDir) *cloneFile {
	return &cloneFile{vfile.Node{Path: d.Path + "/clone", Mode: 0o444}, d}
}

func (f *cloneFile) Open(uint8) (ninep.Handle, error) {
	return vfile.ReadOnly(&cloneReader{search: f.search}), nil
}

// cloneReader waits for a read because 9pfuse answers access(2) by opening and
// clunking the file, and fish calls that on each path it highlights or completes.
type cloneReader struct {
	search *searchDir
	name   string // empty until the first read
}

func (r *cloneReader) ReadAt(p []byte, off int64) (int, error) {
	if r.name == "" {
		r.name = r.search.allocateHandle().Name() + "\n"
	}

	return strings.NewReader(r.name).ReadAt(p, off)
}

func (*cloneReader) Close() error { return nil }
