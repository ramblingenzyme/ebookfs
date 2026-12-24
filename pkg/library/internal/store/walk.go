package store

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

// Walk treats a directory as a book if it holds a meta.toml sidecar. A
// directory it cannot read is logged and skipped, so one bad permission does
// not keep the rest of the library from opening
// (adrs/0039-an-unreadable-book-directory-is-skipped-not-fatal.md).
func (s *Store) Walk() ([]book.File, error) {
	var entries []book.File

	err := filepath.WalkDir(s.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return s.walkError(path, err)
		}

		if !d.IsDir() {
			return nil
		}

		if path == filepath.Join(s.root, trashDirName) {
			return filepath.SkipDir // deleted books; reindexing them would undo the delete
		}

		if _, err := os.Stat(filepath.Join(path, metaFilename)); errors.Is(err, fs.ErrNotExist) {
			return nil // not a book directory; keep descending
		} else if err != nil {
			return s.walkError(path, err)
		}

		rel, err := filepath.Rel(s.root, path)
		if err != nil {
			return err
		}

		name, format, err := findFile(path)
		if err != nil {
			return filepath.SkipDir // directory has meta.toml but no book file; skip it rather than aborting the walk
		}

		entries = append(entries, book.File{
			Path:   filepath.Join(rel, name),
			Format: format,
		})

		return filepath.SkipDir // a book directory has no nested books
	})

	return entries, err
}

// walkError fails the walk only when the root itself is unreadable. WalkDir
// reports errors only on directories, so any other path is one to skip.
func (s *Store) walkError(path string, err error) error {
	if path == s.root {
		return err
	}

	slog.Warn("skipping unreadable directory", "path", path, "error", err)

	return filepath.SkipDir
}

func findFile(dir string) (name string, format book.Format, err error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "", "", err
	}

	for _, format := range book.Formats {
		for _, e := range ents {
			if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), format.Extension()) {
				return e.Name(), format, nil
			}
		}
	}

	return "", "", fmt.Errorf("no book file in %s", dir)
}
