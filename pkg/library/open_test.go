package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanInboxTemp(t *testing.T) {
	dir := t.TempDir()
	// Upload-like files.
	if err := os.WriteFile(filepath.Join(dir, "upload-abc.epub"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "upload-def"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Stale epub (old release).
	if err := os.WriteFile(filepath.Join(dir, "stale.epub"), []byte("z"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Hook scratch dir.
	if err := os.MkdirAll(filepath.Join(dir, "hooks-xyz"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Should be left alone.
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := cleanInboxTemp(dir); err != nil {
		t.Fatal(err)
	}

	// Upload files should be gone.
	for _, name := range []string{"upload-abc.epub", "upload-def", "stale.epub"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s still exists", name)
		}
	}
	// hooks dir should be gone.
	if _, err := os.Stat(filepath.Join(dir, "hooks-xyz")); !os.IsNotExist(err) {
		t.Error("hooks-xyz still exists")
	}
	// Unrelated file should remain.
	if _, err := os.Stat(filepath.Join(dir, "readme.txt")); err != nil {
		t.Error("readme.txt was removed")
	}
}

func TestCleanInboxTempMissingDir(t *testing.T) {
	err := cleanInboxTemp("/nonexistent-dir-xyz")
	if err == nil {
		t.Error("missing dir should error")
	}
}
