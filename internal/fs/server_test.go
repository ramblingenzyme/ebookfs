package fs

import (
	"errors"
	"os"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type countingStats struct{ calls int }

func (c *countingStats) Stats() (*library.Stats, error) {
	c.calls++
	return &library.Stats{}, nil
}

func TestRootWalkRunsNoStatsQuery(t *testing.T) {
	lib := &countingStats{}
	stats := newStatsFile(lib)

	root, err := newRootDir(stats, newInboxDir(nil, nil))
	epubtest.Must(t, err)

	lib.calls = 0

	if _, err := root.Walk(".Trash"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("walk to a missing name: %v", err)
	}

	if n, err := root.Walk("stats"); n != stats || err != nil {
		t.Errorf("walk to stats: %v, %v", n, err)
	}

	if lib.calls != 0 {
		t.Errorf("walks ran the stats query %d times", lib.calls)
	}
}
