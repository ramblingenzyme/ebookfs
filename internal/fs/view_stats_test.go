package fs

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ramblingenzyme/go9p/fs"

	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func TestFormatStats(t *testing.T) {
	added := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	modified := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	s := &library.Stats{
		Books: 3, Authors: 2, Series: 1, Tags: 4,
		TotalSize: 12345, LastAdded: added, LastModified: modified,
	}
	got := formatStats(s)

	for _, want := range []string{
		"books: 3\n",
		"authors: 2\n",
		"series: 1\n",
		"tags: 4\n",
		"total-size: 12345\n",
		"last-added: 2026-01-02T03:04:05Z\n",
		"last-modified: 2026-06-07T08:09:10Z\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("formatStats() = %q, want it to contain %q", got, want)
		}
	}

	zero := formatStats(&library.Stats{})
	for _, want := range []string{"last-added: \n", "last-modified: \n"} {
		if !strings.Contains(zero, want) {
			t.Errorf("formatStats() with zero times = %q, want it to contain %q", zero, want)
		}
	}
}

var errStats = errors.New("stats failed")

type failingStats struct{}

func (failingStats) Stats() (*library.Stats, error) { return nil, errStats }

func TestStatsFileOpenFailsWithTheLibrary(t *testing.T) {
	f, _ := fs.NewFS("glenda", "glenda", 0o555, fs.IgnorePermissions())

	if err := newStatsFile(f, failingStats{}).Open(1, 0); !errors.Is(err, errStats) {
		t.Errorf("Open err = %v, want the library's", err)
	}
}
