// Package store owns the library's on-disk layout: where a book directory
// lives, what it is called, and what sits inside it. The index is derived from
// what this package reports (adrs/0002-filesystem-as-source-of-truth.md), so the two disagree only
// when something edits the tree behind it.
package store

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/drift"
)

type Store struct {
	root string // absolute path to the library root
}

func New(root string) *Store {
	return &Store{root: root}
}

func (s *Store) AbsPath(relPath string) string {
	return filepath.Join(s.root, relPath)
}

func (s *Store) Root() string { return s.root }

// PathTaken reports whether the library already holds a file for these
// authors and this title with the given format.
// Mirrored by Index.Exists, but this covers when book wasn't indexed
// and is still on disk.
//
// Being path-derived it can miss, since author order and FAT
// sanitization both change the path.
//
// Each book lives in a subdirectory named "Title (id)" under the author
// directory, so those are walked rather than globbed; titles may contain
// [], ? and *.
func (s *Store) PathTaken(authors []book.Author, title string, format book.Format) bool {
	authorDir := filepath.Join(s.root, authorDirName(authors))

	entries, err := os.ReadDir(authorDir)
	if err != nil {
		return false
	}

	target := bookFilename(authors, title, format)

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		path := filepath.Join(authorDir, entry.Name(), target)
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}

	return false
}

// Stat returns a failure rather than defaulting it away. A caller recording a
// directory it could not observe stores the zero drift.PathInfo, which says
// what that costs.
func (s *Store) Stat(loc book.File) (drift.PathInfo, error) {
	bookFI, err := os.Stat(s.AbsPath(loc.Path))
	if err != nil {
		return drift.PathInfo{}, err
	}

	metaFI, err := os.Stat(s.metaPath(loc))
	if err != nil {
		return drift.PathInfo{}, err
	}

	return drift.PathInfo{
		Size:      bookFI.Size(),
		Mtime:     bookFI.ModTime(),
		MetaSize:  metaFI.Size(),
		MetaMtime: metaFI.ModTime(),
	}, nil
}

// Move renames the book directory, then the file inside it, rolling the
// directory back if the file rename fails. It then removes the old author
// directory if that left it empty.
func (s *Store) Move(from, to book.File) error {
	if from.Path == to.Path {
		return nil
	}

	fromDir := s.AbsPath(from.Dir())
	toDir := s.AbsPath(to.Dir())

	rollbackFn, err := s.renameDir(fromDir, toDir)
	if err != nil {
		return err
	}

	fromName := filepath.Join(toDir, from.Filename())
	toName := filepath.Join(toDir, to.Filename())

	if toName != fromName {
		if err := atomicfs.Rename(fromName, toName); err != nil {
			rollbackFn(err)
			return err
		}
	}

	return removeIfEmpty(filepath.Dir(fromDir))
}

func (s *Store) renameDir(fromDir, toDir string) (func(error), error) {
	if fromDir == toDir {
		return func(_ error) {}, nil
	}

	if _, err := os.Stat(toDir); err == nil {
		return nil, fmt.Errorf("destination already exists: %s", toDir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	if err := atomicfs.MkdirAll(filepath.Dir(toDir), 0o755); err != nil {
		return nil, err
	}

	// MkdirAll may have created the author directory for this book alone.
	if err := atomicfs.Rename(fromDir, toDir); err != nil {
		_ = removeIfEmpty(filepath.Dir(toDir))
		return nil, err
	}

	return func(err error) {
		rollbackErr := os.Rename(toDir, fromDir)
		if rollbackErr != nil {
			slog.Error("rollback failed after file rename error; directory left in inconsistent state, will be repaired by reindex on next startup",
				"old_path", fromDir, "new_path", toDir, "rollback_error", rollbackErr, "original_error", err)
		}

		_ = removeIfEmpty(filepath.Dir(toDir))
	}, nil
}

// removeIfEmpty is called on an author directory that may have just lost its
// last book. ENOTEMPTY means other books remain and ENOENT means it is already
// gone, so neither is an error here.
func removeIfEmpty(dir string) error {
	if err := os.Remove(dir); err != nil && !errors.Is(err, syscall.ENOTEMPTY) && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}

// trashDirName cannot collide with an author directory, since naming.PathSafe
// trims leading dots.
const trashDirName = ".trash"

// Delete leaves the book whole when it fails, as atomicfs.RemoveAll says.
func (s *Store) Delete(loc book.File) error {
	path := s.AbsPath(loc.Dir())
	if err := atomicfs.RemoveAll(path, filepath.Join(s.root, trashDirName)); err != nil {
		return err
	}

	return removeIfEmpty(filepath.Dir(path))
}

// lastIDName holds the highest book id ever issued. The index's sequence is
// lost with the index, and a rebuild seeds it from the ids still on disk, so a
// deleted newest book's id would be issued again without this floor. It is
// data, not cache: a backup must keep it.
const lastIDName = ".last-id"

// LastID returns the highest id RecordID has written, or 0 when none has.
func (s *Store) LastID() (int64, error) {
	data, err := os.ReadFile(filepath.Join(s.root, lastIDName))
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}

	if err != nil {
		return 0, err
	}

	return strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
}

// RecordID makes id the floor LastID reports. The caller records an id before
// anything on disk carries it, so a crash between the two cannot leave an id
// the floor misses.
func (s *Store) RecordID(id int64) error {
	return atomicfs.Write(filepath.Join(s.root, lastIDName), tempPattern(lastIDName), fmt.Appendf(nil, "%d\n", id))
}

// EmptyTrash removes what a Delete moved to the trash but could not remove.
func (s *Store) EmptyTrash() error {
	return os.RemoveAll(filepath.Join(s.root, trashDirName))
}

func (s *Store) Ingest(srcPath string, loc book.File, meta book.Meta) (book.Meta, drift.PathInfo, error) {
	dir := s.AbsPath(loc.Dir())

	canonicalizeMeta(&meta)

	if err := atomicfs.MkdirAll(dir, 0o755); err != nil {
		return meta, drift.PathInfo{}, err
	}

	// meta.toml goes first, since Walk ignores a directory without one. A book
	// file placed before a failed meta write would sit where no reindex finds it.
	if err := s.writeMeta(loc, &meta); err != nil {
		return meta, drift.PathInfo{}, err
	}

	if err := atomicfs.Rename(srcPath, filepath.Join(dir, loc.Filename())); err != nil {
		return meta, drift.PathInfo{}, err
	}

	mt, err := s.Stat(loc)

	return meta, mt, err
}

func (s *Store) Update(oldLoc, newLoc book.File, meta book.Meta) (book.Meta, drift.PathInfo, error) {
	canonicalizeMeta(&meta)

	if err := s.Move(oldLoc, newLoc); err != nil {
		return meta, drift.PathInfo{}, err
	}

	if err := s.writeMeta(newLoc, &meta); err != nil {
		return meta, drift.PathInfo{}, err
	}

	mt, err := s.Stat(newLoc)

	return meta, mt, err
}

// OpenSidecars returns an os.Root scoped to the book's .sidecar/ subdirectory,
// creating it on demand. Sidecar files are carried along by Move and removed
// by Delete.
//
// Only .sidecar/ is created. A book directory removed outside ebookfs fails
// with os.ErrNotExist rather than coming back empty.
func (s *Store) OpenSidecars(loc book.File) (*os.Root, error) {
	dir := filepath.Join(s.AbsPath(loc.Dir()), ".sidecar")
	if err := atomicfs.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}

	return os.OpenRoot(dir)
}
