package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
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

func TestWalkFindsTheBookFile(t *testing.T) {
	for name, tc := range map[string]struct {
		files []string
		want  string
	}{
		"no known format":           {[]string{"notes.txt"}, ""},
		"beside an unknown format":  {[]string{"a.txt", "Book.pdf"}, "Book.pdf"},
		"companion of a later kind": {[]string{"Appendix.pdf", "Book.epub"}, "Book.epub"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "Author", "Title (1)")
			epubtest.Must(t, os.MkdirAll(dir, 0o755))

			for _, f := range append(tc.files, "meta.toml") {
				epubtest.Write(t, filepath.Join(dir, f), nil)
			}

			files, err := store.New(root).Walk()
			epubtest.Must(t, err)

			got := ""
			if len(files) > 0 {
				got = filepath.Base(files[0].Path)
			}

			if got != tc.want {
				t.Errorf("Walk found %q, want %q", got, tc.want)
			}
		})
	}
}

// A cut name keeps one more byte before ".pdf" than before ".epub", so each
// format has its own.
func TestPathTakenByAnyFormat(t *testing.T) {
	for _, onDisk := range book.Formats {
		for _, name := range []string{"T", strings.Repeat("t", 300)} {
			s := store.New(t.TempDir())
			f := formats.Filing{Group: "A", Name: name, Credit: "A"}
			loc := s.Layout(f, 1, onDisk)

			epubtest.Must(t, os.MkdirAll(s.AbsPath(loc.Dir()), 0o755))
			epubtest.Write(t, s.AbsPath(loc.Path), nil)

			if !s.PathTaken(f) {
				t.Errorf("%d-byte name held as %s not found", len(name), onDisk)
			}
		}
	}
}

func TestLongNameIsCutBeforeTheTail(t *testing.T) {
	f := formats.Filing{Group: "S", Name: strings.Repeat("s", 300), Tail: "v02 #1/2"}
	loc := store.New(t.TempDir()).Layout(f, 7, book.FormatCBZ)

	dir, file := filepath.Base(loc.Dir()), loc.Filename()
	if len(dir) != 255 || !strings.HasSuffix(dir, "s v02 #1-2 (7)") || len(file) != 255 || !strings.HasSuffix(file, "s v02 #1-2.cbz") {
		t.Errorf("got %q and %q", dir, file)
	}
}
