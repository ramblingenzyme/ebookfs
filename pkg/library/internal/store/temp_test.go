package store

import (
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/epub"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

func testRegistry() *formats.Registry { return formats.NewRegistry(epub.NewFormat()) }

func TestRemoveStaleTempsMissingRoot(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "nonexistent"))
	if err := s.RemoveStaleTemps(testRegistry()); err == nil {
		t.Error("RemoveStaleTemps on a missing root: want an error")
	}
}
