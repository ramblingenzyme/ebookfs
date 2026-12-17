package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/store"
)

func TestStatMissingMeta(t *testing.T) {
	dir := t.TempDir()
	s := store.New(dir)
	loc := book.File{Path: "A/B (1)/b.epub", Format: book.FormatEPUB}

	if err := os.MkdirAll(filepath.Dir(s.AbsPath(loc.Path)), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(s.AbsPath(loc.Path), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// No meta.toml → error.
	if _, err := s.Stat(loc); err == nil {
		t.Fatal("Stat succeeded with missing meta.toml")
	}
}

func TestMoveFaultRollsBack(t *testing.T) {
	dir := t.TempDir()
	s := store.New(dir)

	from := book.File{Path: "A/Book (1)/Book - A.epub", Format: book.FormatEPUB}
	to := book.File{Path: "B/Book (1)/Book - B.epub", Format: book.FormatEPUB}

	if err := os.MkdirAll(s.AbsPath(from.Dir()), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(s.AbsPath(from.Path), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Fault trips on the 2nd call: the first is in renameDir's MkdirAll,
	// the second in renameDir's Rename (which succeeds), then in Move's
	// file rename. Let's fault on the file rename (3rd fault call).
	count := 0
	atomicfs.Fault = func() error {
		count++
		if count == 3 {
			return os.ErrPermission
		}

		return nil
	}

	defer func() { atomicfs.Fault = nil }()

	err := s.Move(from, to)
	if err == nil {
		t.Fatal("Move succeeded despite fault on file rename")
	}

	// Source should be rolled back.
	if _, err := os.Stat(s.AbsPath(from.Path)); err != nil {
		t.Error("rollback did not restore source directory:", err)
	}
}

func TestDeleteNonexistent(t *testing.T) {
	dir := t.TempDir()
	s := store.New(dir)
	loc := book.File{Path: "A/B (1)/b.epub", Format: book.FormatEPUB}

	// Delete of non-existent path: RemoveAll via atomicfs handles this like os.RemoveAll.
	err := s.Delete(loc)
	// The path doesn't exist — atomicfs.RemoveAll returns nil for missing paths.
	if err != nil {
		t.Errorf("Delete of missing path: %v", err)
	}
}

func TestWalkNonEpubFile(t *testing.T) {
	dir := t.TempDir()
	s := store.New(dir)
	bookDir := filepath.Join(dir, "Author", "Title (1)")

	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(bookDir, "meta.toml"), []byte("id = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(bookDir, "notabook.pdf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := s.Walk()
	if err != nil {
		t.Fatal(err)
	}

	if len(files) != 0 {
		t.Errorf("non-epub should not be found: %v", files)
	}
}
