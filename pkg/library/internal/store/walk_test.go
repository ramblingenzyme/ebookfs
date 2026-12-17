package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWalkSkipsTrash(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)

	trashDir := filepath.Join(dir, trashDirName)
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// A book in the trash should not be found.
	bookDir := filepath.Join(trashDir, "container")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(bookDir, "x.epub"), []byte("z"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(bookDir, "meta.toml"), []byte("id = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := s.Walk()
	if err != nil {
		t.Fatal(err)
	}

	if len(files) != 0 {
		t.Errorf("Walk found %d books in trash, want 0", len(files))
	}
}
