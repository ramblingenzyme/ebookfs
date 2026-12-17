package index

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/fsutil"
)

func TestMmapPragma(t *testing.T) {
	tests := []struct {
		fs     fsutil.FSType
		want   string
		wantNE bool
	}{
		{fsutil.FSTypeNFS, "mmap_size(0)", false},
		{fsutil.FSTypeSMB2, "mmap_size(0)", false},
		{fsutil.FSTypeLocal, "mmap_size(0)", true},
	}
	for _, tc := range tests {
		got := mmapPragma(tc.fs)
		if tc.wantNE {
			if got == tc.want {
				t.Errorf("fs=%v = %q, want something else", tc.fs, got)
			}
		} else if got != tc.want {
			t.Errorf("fs=%v got=%s want %s", tc.fs, got, tc.want)
		}
	}
}

func TestBusyPragma(t *testing.T) {
	tests := []struct {
		fs   fsutil.FSType
		want string
	}{
		{fsutil.FSTypeSMB2, "busy_timeout(60000)"},
		{fsutil.FSTypeCIFS, "busy_timeout(60000)"},
		{fsutil.FSTypeLocal, "busy_timeout(5000)"},
		{fsutil.FSTypeNFS, "busy_timeout(5000)"},
	}
	for _, tc := range tests {
		if got := busyPragma(tc.fs); got != tc.want {
			t.Errorf("fs=%v got=%s want %s", tc.fs, got, tc.want)
		}
	}
}

func TestPragmas(t *testing.T) {
	first := []struct {
		name string
		fn   func(fsutil.FSType) []string
		fs   fsutil.FSType
		idx  int
		want string
	}{
		{"nfs journal", writerPragmas, fsutil.FSTypeNFS, 0, "journal_mode(DELETE)"},
		{"nfs sync", writerPragmas, fsutil.FSTypeNFS, 1, "synchronous(FULL)"},
		{"local wal", writerPragmas, fsutil.FSTypeLocal, 0, "journal_mode(WAL)"},
		{"nfs reader", readerPragmas, fsutil.FSTypeNFS, 0, "journal_mode(DELETE)"},
		{"local reader", readerPragmas, fsutil.FSTypeLocal, 0, "journal_mode(WAL)"},
	}
	for _, tc := range first {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.fn(tc.fs)
			if got[tc.idx] != tc.want {
				t.Errorf("[%d] = %s, want %s", tc.idx, got[tc.idx], tc.want)
			}
		})
	}

	has := []struct {
		name string
		fn   func(fsutil.FSType) []string
		fs   fsutil.FSType
		want string
	}{
		{"smb exclusive", writerPragmas, fsutil.FSTypeSMB2, "locking_mode(EXCLUSIVE)"},
		{"local foreign keys", writerPragmas, fsutil.FSTypeLocal, "foreign_keys(ON)"},
		{"local query only", readerPragmas, fsutil.FSTypeLocal, "query_only"},
	}
	for _, tc := range has {
		found := false

		for _, p := range tc.fn(tc.fs) {
			if p == tc.want {
				found = true
			}
		}

		if !found {
			t.Errorf("%s: %q missing", tc.name, tc.want)
		}
	}
}

func TestNewOpID(t *testing.T) {
	ids := make(map[string]bool)

	for range 100 {
		id := newOpID()
		if len(id) != 32 {
			t.Fatalf("length = %d, want 32", len(id))
		}

		if ids[id] {
			t.Fatal("duplicate op id")
		}

		ids[id] = true
	}
}
