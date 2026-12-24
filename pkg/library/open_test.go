package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

func TestCleanInboxTemp(t *testing.T) {
	dir := t.TempDir()
	epubtest.Must(t, os.Mkdir(filepath.Join(dir, "hooks-xyz"), 0o755))

	for _, name := range []string{"upload-abc.epub", "upload-def", "stale.epub", "readme.txt", "manual.pdf"} {
		epubtest.Write(t, filepath.Join(dir, name), nil)
	}

	epubtest.Must(t, cleanInboxTemp(dir))

	entries, err := os.ReadDir(dir)
	epubtest.Must(t, err)

	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}

	if want := []string{"manual.pdf", "readme.txt"}; !slices.Equal(left, want) {
		t.Errorf("left %q, want %q", left, want)
	}
}

func TestCleanInboxTempMissingDir(t *testing.T) {
	err := cleanInboxTemp("/nonexistent-dir-xyz")
	if err == nil {
		t.Error("missing dir should error")
	}
}
