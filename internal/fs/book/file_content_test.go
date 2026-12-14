package book

import (
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/libtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/util"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func newTestEpubFile(t *testing.T, name string, lib ContentReader, get func() *library.Book) *contentFile {
	t.Helper()
	return newContentFile(newStat(util.NewTestFS(t), name, 0o444), lib, get)
}

// Stat reports the book's current filename and the size the index recorded,
// without touching the disk. Building the file as stale.epub with no reader,
// over a path relative to a store root the test never enters, shows both. With
// no book, it keeps the name it was built with.
func TestEpubFileStat(t *testing.T) {
	b := libtest.Book(t, libtest.Seed{ID: 1, Title: "Test", Authors: []string{"Author"}})
	for _, tc := range []struct {
		name     string
		book     func() *library.Book
		wantName string
		wantLen  uint64
	}{
		{"recorded", fixed(b), filepath.Base(b.Path()), uint64(b.Size())},
		{"no book", func() *library.Book { return nil }, "stale.epub", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestEpubFile(t, "stale.epub", nil, tc.book).Stat()
			if s.Name != tc.wantName || s.Length != tc.wantLen {
				t.Errorf("Stat = (%q, %d), want (%q, %d)", s.Name, s.Length, tc.wantName, tc.wantLen)
			}
		})
	}
}
