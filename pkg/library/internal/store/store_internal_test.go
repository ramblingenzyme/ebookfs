package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Move returns before renameDir when the paths match, so only this test
// reaches the same-directory case and a rollback that cannot rename back.
func TestRenameDirEdges(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	from, to := filepath.Join(root, "A", "B (1)"), filepath.Join(root, "C", "B (1)")

	if err := os.MkdirAll(from, 0o755); err != nil {
		t.Fatal(err)
	}

	rollback, err := s.renameDir(from, from)
	if err != nil {
		t.Fatal(err)
	}

	rollback(nil)

	if _, err := os.Stat(from); err != nil {
		t.Fatal("same-directory rename moved it:", err)
	}

	if err := os.WriteFile(filepath.Join(from, "book.epub"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if rollback, err = s.renameDir(from, to); err != nil {
		t.Fatal(err)
	}

	// Something refills the old path before the rollback, which then cannot
	// rename over it. Both directories must survive as they are.
	if err := os.MkdirAll(from, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(from, "other"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}

	rollback(errors.New("file rename failed"))

	for _, p := range []string{filepath.Join(to, "book.epub"), filepath.Join(from, "other")} {
		if _, err := os.Stat(p); err != nil {
			t.Error(err)
		}
	}
}

func TestRenameDirDestExists(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	from := filepath.Join(dir, "A", "B (1)")
	to := filepath.Join(dir, "C", "B (1)")

	if err := os.MkdirAll(from, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(from, "test.epub"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Pre-create destination directory.
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := s.renameDir(from, to)
	if err == nil {
		t.Fatal("expected error when destination exists")
	}

	if !strings.Contains(err.Error(), "destination already exists") {
		t.Errorf("err = %v", err)
	}
}
