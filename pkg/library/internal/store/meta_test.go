package store

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

func TestValidMeta(t *testing.T) {
	tests := []struct {
		name    string
		meta    book.Meta
		wantErr bool
	}{
		{"valid", book.Meta{ID: 1, Rating: 3.5}, false},
		{"zero id", book.Meta{ID: 0}, true},
		{"negative id", book.Meta{ID: -1}, true},
		{"rating 0", book.Meta{ID: 1, Rating: 0}, false},
		{"rating 5", book.Meta{ID: 1, Rating: 5}, false},
		{"rating over 5", book.Meta{ID: 1, Rating: 5.1}, true},
		{"rating negative", book.Meta{ID: 1, Rating: -0.1}, true},
		{"rating nan", book.Meta{ID: 1, Rating: math.NaN()}, true},
		{"empty status ok", book.Meta{ID: 1, Status: ""}, false},
		{"invalid status", book.Meta{ID: 1, Status: "banana"}, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.meta
			err := validMeta(&m)

			if (err != nil) != tc.wantErr {
				t.Errorf("validMeta() err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestReadMetaMissing(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	loc := book.File{Path: "A/B (1)/b.epub", Format: book.FormatEPUB}

	_, err := s.ReadMeta(loc)
	if !os.IsNotExist(err) {
		t.Errorf("expected not-exist error, got %v", err)
	}
}

func TestReadMetaInvalidID(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	loc := book.File{Path: "A/B (1)/b.epub", Format: book.FormatEPUB}

	path := s.metaPath(loc)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("id = 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := s.ReadMeta(loc)
	if err == nil {
		t.Fatal("expected validation error for id=0")
	}
}

func TestLastID(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)

	// No file → 0.
	id, err := s.LastID()
	if err != nil {
		t.Fatal(err)
	}

	if id != 0 {
		t.Errorf("LastID on fresh store = %d, want 0", id)
	}

	// Record an id.
	if err := s.RecordID(99); err != nil {
		t.Fatal(err)
	}

	id, err = s.LastID()
	if err != nil {
		t.Fatal(err)
	}

	if id != 99 {
		t.Errorf("LastID = %d, want 99", id)
	}
}

func TestReadMetaDuplicateTags(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	loc := book.File{Path: "A/B (1)/b.epub", Format: book.FormatEPUB}
	path := s.metaPath(loc)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// FirstOf dedup keeps the first occurrence.
	if err := os.WriteFile(path, []byte("id = 1\ncustom_tags = [\"x\", \"y\", \"x\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := s.ReadMeta(loc)
	if err != nil {
		t.Fatal(err)
	}
	// sliceutil.FirstOf should deduplicate to first occurrences.
	if len(m.Tags) != 2 {
		t.Errorf("tags = %v, want 2 unique", m.Tags)
	}
}
