package views_test

import (
	"errors"
	"testing"

	"github.com/ramblingenzyme/go9p/fs"

	"github.com/ramblingenzyme/ebookfs/internal/fs/views"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

var errStats = errors.New("stats failed")

type failingStats struct{}

func (failingStats) Stats() (*library.Stats, error) { return nil, errStats }

func TestStatsFileOpenFailsWithTheLibrary(t *testing.T) {
	f, _ := fs.NewFS("glenda", "glenda", 0o555, fs.IgnorePermissions())

	if err := views.NewStatsFile(f, failingStats{}).Open(1, 0); !errors.Is(err, errStats) {
		t.Errorf("Open err = %v, want the library's", err)
	}
}
