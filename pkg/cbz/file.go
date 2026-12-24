package cbz

import (
	"archive/zip"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/ramblingenzyme/ebookfs/internal/zipfile"
)

// An entry's declared size is whatever the file claims, so these bound what a
// small file can make the package hold in memory. ComicInfo.xml is also parsed
// into a tree, which costs more than its bytes, so its limit is tighter.
const (
	maxEntrySize     = 32 << 20
	maxComicInfoSize = 16 << 20
)

const comicInfoName = "ComicInfo.xml"

var (
	// ErrNotCBZ wraps a failure to read the file as a zip archive holding at
	// least one page.
	ErrNotCBZ = errors.New("not a valid cbz")
	// ErrTooLarge wraps a refusal to read an entry over a size limit. The
	// README lists the limits.
	ErrTooLarge = zipfile.ErrTooLarge
	// ErrClosed is returned by a File's methods after Close.
	ErrClosed = errors.New("cbz file is closed")
	// ErrInvalidValue wraps a refusal of a value the caller set, such as a
	// writer's name holding a comma. A different value can succeed.
	ErrInvalidValue = errors.New("value cannot be written")
)

var pageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true,
	".avif": true, ".jxl": true, ".bmp": true, ".tif": true, ".tiff": true,
}

// File is an open CBZ archive whose pages have been listed. ComicInfo.xml is
// not parsed; Open does that.
type File struct {
	file   *os.File
	zip    *zip.Reader
	path   string
	pages  []string
	info   string // ComicInfo.xml's entry name, or ""
	closed bool
}

// OpenFile opens the CBZ at path without parsing its ComicInfo.xml, which it
// need not have.
func OpenFile(path string) (_ *File, err error) {
	osf, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			osf.Close()
		}
	}()

	fi, err := osf.Stat()
	if err != nil {
		return nil, err
	}

	zr, err := zip.NewReader(osf, fi.Size())
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", path, ErrNotCBZ, err)
	}

	pages := listPages(zr)
	if len(pages) == 0 {
		return nil, fmt.Errorf("%s: %w: no page images", path, ErrNotCBZ)
	}

	return &File{file: osf, zip: zr, path: path, pages: pages, info: findComicInfo(zr)}, nil
}

// Close closes the file. Calling it again returns ErrClosed.
func (f *File) Close() error {
	if f.closed {
		return ErrClosed
	}

	f.closed = true

	return f.file.Close()
}

// Closed reports whether Close has been called. A handle often outlives the
// comic it was opened for, so a wrapper needs to tell a closed file apart from
// its own reasons for returning nothing.
func (f *File) Closed() bool { return f.closed }

// Pages returns the entry names of the page images in reading order. The format
// defines no order, so this is the one comic readers use: by name, ignoring
// case, with "page10" after "page9".
func (f *File) Pages() []string { return slices.Clone(f.pages) }

// CoverPath returns the entry name of the cover, which is the first page.
func (f *File) CoverPath() string { return f.pages[0] }

// Cover returns the cover image.
func (f *File) Cover() ([]byte, error) { return f.ReadEntry(f.CoverPath()) }

// ReadAt implements io.ReaderAt on the raw bytes of the CBZ file.
func (f *File) ReadAt(p []byte, off int64) (int, error) {
	if f.closed {
		return 0, ErrClosed
	}

	return f.file.ReadAt(p, off)
}

// ReadEntry returns an entry's contents. If two entries share a name, it reads
// the first.
func (f *File) ReadEntry(name string) ([]byte, error) {
	if f.closed {
		return nil, ErrClosed
	}

	return zipfile.Read(f.zip, name, maxEntrySize)
}

// Size returns an entry's uncompressed size without decompressing it, or 0 if
// there is no such entry.
func (f *File) Size(name string) int64 {
	if e := zipfile.Entry(f.zip, name); e != nil && !f.closed {
		return int64(e.UncompressedSize64)
	}

	return 0
}

// findComicInfo returns the entry name of the ComicInfo.xml nearest the
// archive's root, or "". Nothing specifies where it goes, and an archive made by
// zipping a folder holds it inside that folder.
func findComicInfo(zr *zip.Reader) string {
	found := ""

	for _, e := range zr.File {
		_, base := path.Split(e.Name) // "" for a directory

		if strings.EqualFold(base, comicInfoName) && !hidden(e.Name) &&
			(found == "" || strings.Count(e.Name, "/") < strings.Count(found, "/")) {
			found = e.Name
		}
	}

	return found
}

func listPages(zr *zip.Reader) []string {
	var pages []string

	for _, e := range zr.File {
		if pageExts[strings.ToLower(path.Ext(e.Name))] && !hidden(e.Name) {
			pages = append(pages, e.Name)
		}
	}

	slices.SortStableFunc(pages, func(a, b string) int {
		return compareNatural(strings.ToLower(a), strings.ToLower(b))
	})

	return pages
}

// hidden matches the copies macOS adds to a zip: "__MACOSX/._page1.jpg" has a
// page's name but holds Finder metadata.
func hidden(name string) bool {
	return strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(path.Base(name), ".")
}

// compareNatural orders strings as text, except that a run of digits in both
// compares by its value.
func compareNatural(a, b string) int {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da == "" || db == "" {
			if a[0] != b[0] {
				return cmp.Compare(a[0], b[0])
			}

			a, b = a[1:], b[1:]

			continue
		}

		// Compared as text, since a run can be too long for an integer.
		na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
		if c := cmp.Or(cmp.Compare(len(na), len(nb)), cmp.Compare(na, nb)); c != 0 {
			return c
		}

		a, b = a[len(da):], b[len(db):]
	}

	return cmp.Compare(len(a), len(b))
}

func digits(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, "0123456789"))]
}
