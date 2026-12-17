package atomicfs_test

import (
	"errors"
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

func TestWriteBadPath(t *testing.T) {
	// CreateTemp fails when the directory doesn't exist.
	err := atomicfs.Write("/nonexistent-dir-xyz/file.txt", ".tmp-*", []byte("x"))
	if err == nil {
		t.Fatal("Write to nonexistent dir succeeded")
	}
}

func TestRenameBadSrc(t *testing.T) {
	dir := t.TempDir()

	err := atomicfs.Rename(filepath.Join(dir, "nope"), filepath.Join(dir, "x"))
	if err == nil {
		t.Fatal("Rename of nonexistent src succeeded")
	}
}

func TestMkdirFault(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "sub")

	atomicfs.Fault = alwaysFault
	defer func() { atomicfs.Fault = nil }()

	err := atomicfs.Mkdir(target, 0o755)
	if err == nil {
		t.Fatal("Mkdir succeeded under fault")
	}

	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("directory was created despite fault")
	}
}

func TestMkdirAllFault(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "a", "b", "c")

	atomicfs.Fault = alwaysFault
	defer func() { atomicfs.Fault = nil }()

	err := atomicfs.MkdirAll(target, 0o755)
	if err == nil {
		t.Fatal("MkdirAll succeeded under fault")
	}

	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("directory was created despite fault")
	}
}
