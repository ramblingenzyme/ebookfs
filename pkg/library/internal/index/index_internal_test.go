package index

import (
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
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

// crashHelperEnv selects the work TestCrashHelper does in a child process.
const crashHelperEnv = "INDEX_CRASH_HELPER"

// Not a test of its own. It dies by SIGKILL mid-work, so the files it leaves
// are the ones a real crash leaves.
func TestCrashHelper(t *testing.T) {
	path := os.Getenv("INDEX_CRASH_PATH")
	switch os.Getenv(crashHelperEnv) {
	case "wal":
		db := openPragmas(t, path, "journal_mode(WAL)", "synchronous(NORMAL)")
		mustExec(t, db, "CREATE TABLE t(x BLOB)")
		mustExec(t, db, "INSERT INTO t VALUES (zeroblob(1000))")
	case "mid-write":
		db := openPragmas(t, path, writerPragmas(fsutil.FSTypeCIFS)...)
		// A small cache spills uncommitted pages to the database file, which is
		// the state only the journal can undo.
		mustExec(t, db, "PRAGMA cache_size=10")
		mustExec(t, db, "BEGIN")

		for range 100 {
			mustExec(t, db, "INSERT INTO t VALUES (zeroblob(10000))")
		}
	default:
		t.Skip("runs only as a child of the crash tests")
	}

	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
}

func crashChild(t *testing.T, work, path string) {
	t.Helper()

	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashHelper$")

	cmd.Env = append(os.Environ(), crashHelperEnv+"="+work, "INDEX_CRASH_PATH="+path)

	var exitErr *exec.ExitError

	if err := cmd.Run(); !errors.As(err, &exitErr) || exitErr.ExitCode() != -1 {
		t.Fatalf("crash helper err = %v, want death by signal", err)
	}
}

func openPragmas(t *testing.T, path string, pragmas ...string) *sql.DB {
	t.Helper()

	db, err := sql.Open("sqlite", dsn(path, pragmas...))
	if err != nil {
		t.Fatal(err)
	}

	db.SetMaxOpenConns(1)

	return db
}

func mustExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()

	if _, err := db.Exec(query); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func countRows(t *testing.T, db *sql.DB) int {
	t.Helper()

	var n int
	if err := db.QueryRow("SELECT count(*) FROM t").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}

	return n
}

// An index a crashed WAL build left behind, -wal and all, converts to DELETE on
// the next open with its committed rows. PRAGMA journal_mode doesn't fail when
// it can't switch, so only the read-back shows the conversion happened.
func TestSMBPragmasConvertCrashedWALIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	crashChild(t, "wal", path)

	if fi, err := os.Stat(path + "-wal"); err != nil || fi.Size() == 0 {
		t.Fatalf("crash left no -wal to convert: %v, %v", fi, err)
	}

	for range 2 {
		db := openPragmas(t, path, writerPragmas(fsutil.FSTypeCIFS)...)

		var mode string

		if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
			t.Fatal(err)
		}

		if mode != "delete" {
			t.Errorf("journal_mode = %q, want delete", mode)
		}

		if n := countRows(t, db); n != 1 {
			t.Errorf("rows = %d, want 1", n)
		}

		for _, suffix := range []string{"-shm", "-wal"} {
			if _, err := os.Stat(path + suffix); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s present while open: %v", suffix, err)
			}
		}

		db.Close()
	}
}

// A crash mid-transaction leaves a hot journal, and the next open rolls it back.
func TestSMBPragmasRecoverCrashMidWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	db := openPragmas(t, path, writerPragmas(fsutil.FSTypeCIFS)...)
	mustExec(t, db, "CREATE TABLE t(x BLOB)")
	mustExec(t, db, "INSERT INTO t VALUES (zeroblob(1000))")
	db.Close()

	crashChild(t, "mid-write", path)

	if fi, err := os.Stat(path + "-journal"); err != nil || fi.Size() == 0 {
		t.Fatalf("crash left no hot journal: %v, %v", fi, err)
	}

	db = openPragmas(t, path, writerPragmas(fsutil.FSTypeCIFS)...)
	defer db.Close()

	if n := countRows(t, db); n != 1 {
		t.Errorf("rows = %d, want the 1 committed before the crash", n)
	}

	var check string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Errorf("integrity_check = %q, %v", check, err)
	}
}
