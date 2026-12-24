// Package atomicfs provides atomic file operations with fsync guarantees. A nil
// return means the data reached disk and the rename landed. The rename survives
// a crash unless syncDir logged a failure.
package atomicfs

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// Fault, when set, runs before each step that changes the filesystem, and its
// error fails that step. Tests set it to inject faults.
var Fault func() error

func fault() error {
	if Fault == nil {
		return nil
	}

	return Fault()
}

// Write replaces path with data through a temp file named by pattern, in
// os.CreateTemp form, beside it. A failure leaves path unchanged.
func Write(path, pattern string, data []byte) error {
	return replace(path, pattern, func(tmp *os.File) error {
		_, err := tmp.Write(data)
		return err
	}, nil)
}

// Rewrite is Write for a file that exists, whose permissions it keeps. write
// produces the contents, and path is replaced only if check then accepts the
// temp file.
func Rewrite(path, pattern string, write func(io.Writer) error, check func(tmp string) error) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}

	return replace(path, pattern, func(tmp *os.File) error {
		if err := write(tmp); err != nil {
			return err
		}

		return tmp.Chmod(fi.Mode().Perm())
	}, check)
}

func replace(path, pattern string, fill func(*os.File) error, check func(tmp string) error) error {
	if err := fault(); err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}

	defer os.Remove(tmp.Name())

	err = fill(tmp)
	if err == nil {
		err = fault()
	}

	if err == nil {
		err = tmp.Sync()
	}

	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}

	if err != nil {
		return fmt.Errorf("writing temp file: %w", err)
	}

	if check != nil {
		if err := check(tmp.Name()); err != nil {
			return err
		}
	}

	if err := Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("renaming: %w", err)
	}

	return nil
}

// WriteRoot replaces name inside root with data, like Write. Its temp name is
// fixed, so the caller serializes writers of the same name.
func WriteRoot(root *os.Root, name string, data []byte) error {
	tmpName := "." + name + ".tmp"
	defer root.Remove(tmpName)

	if err := fault(); err != nil {
		return err
	}

	tmp, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}

	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}

	if err != nil {
		return err
	}

	if err := fault(); err != nil {
		return err
	}

	if err := root.Rename(tmpName, name); err != nil {
		return err
	}

	syncDir(root.Open("."))

	return nil
}

// Rename atomically renames src to dst and fsyncs both parent directories. An
// error means nothing moved. The destination syncs first, so a crash between
// the two can leave both names but cannot lose the file.
func Rename(src, dst string) error {
	if err := fault(); err != nil {
		return err
	}

	if err := os.Rename(src, dst); err != nil {
		return err
	}

	srcDir, dstDir := filepath.Dir(src), filepath.Dir(dst)
	syncDir(os.Open(dstDir))

	if srcDir != dstDir {
		syncDir(os.Open(srcDir))
	}

	return nil
}

// RemoveAll removes path by renaming it into a fresh directory under trash, so
// a failure leaves path whole. os.RemoveAll fails partway, deepest files
// first. trash must be on path's filesystem. Like os.RemoveAll, a missing path
// returns nil.
//
// The removal has happened once the rename lands, so a failure to delete the
// trashed copy is logged and returns nil. The caller empties trash later.
func RemoveAll(path, trash string) error {
	if err := MkdirAll(trash, 0o755); err != nil {
		return err
	}
	// A directory per call, since an earlier copy under the same name may
	// still be in the trash.
	if err := fault(); err != nil {
		return err
	}

	container, err := os.MkdirTemp(trash, "")
	if err != nil {
		return err
	}

	if err := Rename(path, filepath.Join(container, filepath.Base(path))); err != nil {
		os.Remove(container)
		// Asked of path itself, since a trash removed under the rename also
		// fails it with ENOENT.
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			return nil
		}

		return err
	}

	if err := os.RemoveAll(container); err != nil {
		slog.Warn("atomicfs: removed path left in trash", "path", container, "error", err)
	}

	return nil
}

// Mkdir is os.Mkdir plus an fsync of the parent.
func Mkdir(path string, perm os.FileMode) error {
	if err := fault(); err != nil {
		return err
	}

	if err := os.Mkdir(path, perm); err != nil {
		return err
	}

	syncDir(os.Open(filepath.Dir(path)))

	return nil
}

// MkdirAll is os.MkdirAll plus an fsync of each new directory's parent. Rename
// syncs only the directory it lands in, so a crash could otherwise drop that
// directory from its own parent.
func MkdirAll(path string, perm os.FileMode) error {
	var parents []string

	for dir := path; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			break
		}

		parents = append(parents, filepath.Dir(dir))
	}

	if err := fault(); err != nil {
		return err
	}

	if err := os.MkdirAll(path, perm); err != nil {
		return err
	}

	for _, parent := range parents {
		syncDir(os.Open(parent))
	}

	return nil
}

// syncDir takes the results of opening a directory. It logs a failure and
// returns nothing, since the rename has already happened and callers read any
// error as nothing moved. Ingest would delete the book it just filed.
func syncDir(d *os.File, err error) {
	if err == nil {
		defer d.Close()

		err = fault()
	}

	if err == nil {
		err = d.Sync()
	}

	if err != nil {
		slog.Warn("atomicfs: directory fsync failed, a crash could lose its recent changes", "error", err)
	}
}
