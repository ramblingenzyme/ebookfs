package atomicfs_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
)

var errFault = errors.New("fault")

// faultAt returns a Fault func that fails on the nth call (1-indexed).
func faultAt(n int) func() error {
	i := 0

	return func() error {
		i++
		if i == n {
			return errFault
		}

		return nil
	}
}

// alwaysFault returns a Fault func that fails on every call.
func alwaysFault() error { return errFault }

func TestWriteFaults(t *testing.T) {
	// Write calls fault() at two points: before CreateTemp, and after tmp.Write.
	// The rename at the end calls fault() again (inside Rename).
	// So faults 1, 2, and 3 are the ones that matter for Write.
	for step := 1; step <= 3; step++ {
		t.Run("step"+string(rune('0'+step)), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "target.txt")

			if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
				t.Fatal(err)
			}

			atomicfs.Fault = faultAt(step)
			defer func() { atomicfs.Fault = nil }()

			err := atomicfs.Write(path, ".tmp-*", []byte("new"))
			if step == 1 {
				// Fault before CreateTemp: must error.
				if err == nil {
					t.Fatal("Write succeeded with fault at step 1")
				}

				got, _ := os.ReadFile(path)
				if string(got) != "original" {
					t.Errorf("path modified: got %q", got)
				}

				return
			}

			if step == 2 {
				// Fault after tmp.Write: must error, target unchanged.
				if err == nil {
					t.Fatal("Write succeeded with fault at step 2")
				}

				got, _ := os.ReadFile(path)
				if string(got) != "original" {
					t.Errorf("path modified: got %q", got)
				}

				return
			}

			// step 3: fault inside Rename (called by Write).
			// Rename returns the error, Write wraps it.
			if err == nil {
				t.Fatal("Write succeeded with fault at step 3")
			}
		})
	}
}

func TestFailsWithoutASource(t *testing.T) {
	dir := t.TempDir()

	if atomicfs.Write(filepath.Join(dir, "missing", "f"), ".tmp-*", []byte("x")) == nil {
		t.Error("Write into a missing directory succeeded")
	}

	if atomicfs.Rename(filepath.Join(dir, "nope"), filepath.Join(dir, "x")) == nil {
		t.Error("Rename of a missing source succeeded")
	}
}

func TestMkdirFaultLeavesNoDirectory(t *testing.T) {
	atomicfs.Fault = alwaysFault
	defer func() { atomicfs.Fault = nil }()

	for name, tc := range map[string]struct {
		mkdir func(string, os.FileMode) error
		path  string
	}{
		"Mkdir":    {atomicfs.Mkdir, "sub"},
		"MkdirAll": {atomicfs.MkdirAll, filepath.Join("a", "b", "c")},
	} {
		target := filepath.Join(t.TempDir(), tc.path)
		if tc.mkdir(target, 0o755) == nil {
			t.Errorf("%s succeeded under a fault", name)
		}

		if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s created the directory despite the fault", name)
		}
	}
}

// The rename has happened by the time a parent is synced, so a failed sync is
// logged. Returning it would tell the caller nothing moved.
func TestRenameSucceedsWhenADirectorySyncFails(t *testing.T) {
	// Step 1 precedes the rename, step 2 syncs the destination's parent and
	// step 3 the source's.
	for _, step := range []int{2, 3} {
		dir := t.TempDir()
		src, dst := filepath.Join(dir, "a", "f"), filepath.Join(dir, "b", "f")

		for _, d := range []string{filepath.Dir(src), filepath.Dir(dst)} {
			if err := os.Mkdir(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}

		if err := os.WriteFile(src, nil, 0o644); err != nil {
			t.Fatal(err)
		}

		atomicfs.Fault = faultAt(step)
		err := atomicfs.Rename(src, dst)
		atomicfs.Fault = nil

		if _, statErr := os.Stat(dst); err != nil || statErr != nil {
			t.Errorf("sync %d failing: Rename %v, destination %v", step, err, statErr)
		}
	}
}

// Rename syncs only the directory it lands in, so MkdirAll syncs the parent of
// every directory it creates.
func TestMkdirAllSyncsTheParentOfEachNewDirectory(t *testing.T) {
	dir := t.TempDir()

	calls := 0
	atomicfs.Fault = func() error { calls++; return nil }

	defer func() { atomicfs.Fault = nil }()

	// One call guards the mkdir, then one per sync.
	for _, c := range []struct {
		path string
		want int
	}{
		{filepath.Join(dir, "a", "b", "c"), 4},
		{filepath.Join(dir, "a", "b"), 1},
	} {
		calls = 0
		if err := atomicfs.MkdirAll(c.path, 0o755); err != nil || calls != c.want {
			t.Errorf("MkdirAll(%s): %v, %d fault calls, want %d", c.path, err, calls, c.want)
		}
	}
}

// Once path is in the trash the removal has happened, so a trashed copy that
// cannot be deleted still reports success and waits for the next sweep.
func TestRemoveAllSucceedsWhenTheTrashedCopyStays(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}

	dir := t.TempDir()
	path, trash := filepath.Join(dir, "book"), filepath.Join(dir, "trash")
	locked := filepath.Join(path, "locked")

	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(locked, "f"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		left, _ := filepath.Glob(filepath.Join(trash, "*", "book", "locked"))
		for _, d := range left {
			os.Chmod(d, 0o755) //nolint:errcheck // best effort, so TempDir can clean up
		}
	})

	if err := atomicfs.RemoveAll(path, trash); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("path still there: %v", err)
	}

	if left, _ := filepath.Glob(filepath.Join(trash, "*", "book")); len(left) != 1 {
		t.Errorf("trash holds %v, want the undeletable copy", left)
	}
}

func TestRewriteKeepsModeAndChecksFirst(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}

	write := func(w io.Writer) error {
		_, err := io.WriteString(w, "new")
		return err
	}

	for _, tc := range []struct {
		check error
		want  string
	}{{errFault, "old"}, {nil, "new"}} {
		err := atomicfs.Rewrite(p, ".tmp-*", write, func(tmp string) error {
			if got, err := os.ReadFile(tmp); err != nil || string(got) != "new" {
				t.Errorf("check saw %q, %v", got, err)
			}

			return tc.check
		})
		if !errors.Is(err, tc.check) {
			t.Errorf("got %v, want %v", err, tc.check)
		}

		got, err := os.ReadFile(p)
		if err != nil || string(got) != tc.want {
			t.Errorf("got %q, %v, want %q", got, err, tc.want)
		}

		names, err := os.ReadDir(filepath.Dir(p))
		if err != nil || len(names) != 1 {
			t.Errorf("left behind %v, %v", names, err)
		}
	}

	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, %v", fi.Mode(), err)
	}
}
