// Package zipfile reads zip entries within a size limit, and copies an archive
// with some entries rewritten.
package zipfile

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
)

// ErrTooLarge wraps a refusal to read an entry whose declared size is over the
// limit.
var ErrTooLarge = errors.New("too large")

// Entry returns the first entry called name, or nil.
func Entry(zr *zip.Reader, name string) *zip.File {
	for _, e := range zr.File {
		if e.Name == name {
			return e
		}
	}

	return nil
}

// Read returns the contents of the first entry called name.
func Read(zr *zip.Reader, name string, limit uint64) ([]byte, error) {
	e := Entry(zr, name)
	if e == nil {
		return nil, fmt.Errorf("%s: %w", name, fs.ErrNotExist)
	}

	if e.UncompressedSize64 > limit {
		return nil, fmt.Errorf("%s declares %d bytes, over %d: %w", name, e.UncompressedSize64, limit, ErrTooLarge)
	}

	rc, err := e.Open()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	defer rc.Close()

	// archive/zip fails an entry that inflates past its declared size, so the
	// check above bounds this.
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return data, nil
}

// Copy writes files to zw, raw, except the first of each name in edits, which
// it rewrites with the original's method and time.
func Copy(zw *zip.Writer, files []*zip.File, edits map[string][]byte) error {
	done := map[string]bool{}

	for _, f := range files {
		data, edited := edits[f.Name]
		if !edited || done[f.Name] {
			if err := copyEntry(zw, f); err != nil {
				return err
			}

			continue
		}

		done[f.Name] = true

		w, err := zw.CreateHeader(header(f))
		if err != nil {
			return err
		}

		if _, err := w.Write(data); err != nil {
			return err
		}
	}

	return nil
}

// copyEntry copies f raw, unless it is a directory holding an empty compressed
// stream. archive/zip refuses to write a directory's bytes, so that one is
// written with none.
func copyEntry(zw *zip.Writer, f *zip.File) error {
	if strings.HasSuffix(f.Name, "/") && f.CompressedSize64 > 0 && f.UncompressedSize64 == 0 {
		_, err := zw.CreateHeader(header(f))
		return err
	}

	return zw.Copy(f)
}

// header returns what a rewritten entry keeps of f.
func header(f *zip.File) *zip.FileHeader {
	return &zip.FileHeader{
		Name: f.Name, Comment: f.Comment, Method: f.Method, Modified: f.Modified,
		ExternalAttrs: f.ExternalAttrs, CreatorVersion: f.CreatorVersion, NonUTF8: f.NonUTF8,
	}
}
