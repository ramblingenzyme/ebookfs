package epub

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
)

// An entry's declared size is whatever the file claims, so these bound what
// a small file can make the package hold in memory. The package document is
// also parsed into a tree, which costs more than its bytes, so its limit is
// tighter.
const (
	maxEntrySize   = 32 << 20
	maxPackageSize = 16 << 20
)

const (
	mimetypeName  = "mimetype"
	epubMimetype  = "application/epub+zip"
	containerName = "META-INF/container.xml"
	packageType   = "application/oebps-package+xml"
)

var (
	ErrContainer       = errors.New("no container file found")
	ErrNoRootfile      = errors.New("no package rootfile declared in container")
	ErrRootfileMissing = errors.New("declared package rootfile not found in archive")
	ErrNotEpub         = errors.New("not a valid epub")
	// ErrTooLarge wraps a refusal to read an entry whose declared size is over
	// a limit. The README lists the limits.
	ErrTooLarge = errors.New("too large")
)

// ErrClosed is returned by a File's methods after Close.
var ErrClosed = errors.New("epub file is closed")

// File is an open epub archive whose mimetype has been checked and whose
// package document has been found. The package document is not parsed;
// Open does that.
type File struct {
	file   *os.File
	owned  bool // Close closes file; false for OpenFromFile
	zip    *zip.Reader
	path   string
	pkg    string
	closed bool
}

// OpenFile opens the epub at path without parsing its package document.
func OpenFile(path string) (_ *File, err error) {
	osf, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	f, err := OpenFromFile(osf, path)
	if err != nil {
		osf.Close()
		return nil, err
	}

	f.owned = true

	return f, nil
}

// OpenFromFile opens the epub from an already-open file. The caller retains
// ownership of f; on error, f is left open. The path is used only for error
// messages and may be empty.
func OpenFromFile(f *os.File, path string) (_ *File, err error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}

	zr, err := zip.NewReader(f, fi.Size())
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", path, ErrNotEpub, err)
	}

	e := &File{file: f, zip: zr, path: path}
	if err := e.checkMimetype(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	if e.pkg, err = e.findPackage(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return e, nil
}

// Close closes the file. Calling it again returns ErrClosed.
func (f *File) Close() error {
	if f.closed {
		return ErrClosed
	}

	f.closed = true
	if f.owned {
		return f.file.Close()
	}

	return nil
}

// Closed reports whether Close has been called. A handle often outlives the
// book it was opened for, so a wrapper needs to tell a closed file apart from
// its own reasons for returning nothing.
func (f *File) Closed() bool { return f.closed }

// PackagePath returns the package document's path inside the zip. If the
// container lists several, it is the first one the archive holds.
func (f *File) PackagePath() string { return f.pkg }

// ReadAt implements io.ReaderAt on the raw bytes of the epub file.
func (f *File) ReadAt(p []byte, off int64) (int, error) {
	if f.closed {
		return 0, ErrClosed
	}

	return f.file.ReadAt(p, off)
}

// ReadEntry returns an entry's contents. If two entries share a name, it reads
// the first.
//
// File has no OPF method on purpose. Book embeds File, and a File.OPF would
// return the package document without the Book's unsaved edits.
func (f *File) ReadEntry(name string) ([]byte, error) {
	if f.closed {
		return nil, ErrClosed
	}

	return f.read(name, maxEntrySize)
}

// Size returns an entry's uncompressed size without decompressing it, or 0 if
// there is no such entry.
func (f *File) Size(name string) int64 {
	if e := f.entry(name); e != nil && !f.closed {
		return int64(e.UncompressedSize64)
	}

	return 0
}

func (f *File) entry(name string) *zip.File {
	for _, e := range f.zip.File {
		if e.Name == name {
			return e
		}
	}

	return nil
}

func (f *File) has(name string) bool { return f.entry(name) != nil }

func (f *File) read(name string, limit uint64) ([]byte, error) {
	e := f.entry(name)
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

	data, err := io.ReadAll(io.LimitReader(rc, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return data, nil
}

// OCF 3.3 §4.3.3. Trailing whitespace is tolerated, since some producers end
// the file with a newline.
func (f *File) checkMimetype() error {
	if !f.has(mimetypeName) {
		return fmt.Errorf("%w: no mimetype entry", ErrNotEpub)
	}

	data, err := f.read(mimetypeName, maxEntrySize)
	if err != nil {
		return err
	}

	if got := strings.TrimRight(string(data), " \t\r\n"); got != epubMimetype {
		return fmt.Errorf("%w: mimetype %q", ErrNotEpub, got)
	}

	return nil
}

// findPackage returns the first rootfile that exists in the archive. A
// rootfile of another media type is a fallback, so a container that labels
// its only package wrongly still opens.
func (f *File) findPackage() (string, error) {
	if !f.has(containerName) {
		return "", ErrContainer
	}

	data, err := f.read(containerName, maxEntrySize)
	if err != nil {
		return "", err
	}

	doc, err := xmltree.Parse(data)
	if err != nil {
		return "", fmt.Errorf("%s: %w", containerName, err)
	}

	var packages, others []string

	for _, rf := range rootfiles(doc.Root()) {
		p := collapse(xmltree.Attr(rf, "", "full-path"))
		if collapse(xmltree.Attr(rf, "", "media-type")) == packageType {
			packages = append(packages, p)
		} else {
			others = append(others, p)
		}
	}

	for _, p := range append(packages, others...) {
		if name, ok := f.lookup(p); ok {
			return name, nil
		}
	}

	if len(packages) == 0 {
		return "", ErrNoRootfile
	}

	return "", fmt.Errorf("%w: %s", ErrRootfileMissing, packages[0])
}

// rootfiles matches by local name, since a container is located by its path
// and its namespace adds nothing to find the package by.
func rootfiles(root *etree.Element) []*etree.Element {
	var out []*etree.Element

	for _, group := range root.ChildElements() {
		if group.Tag != "rootfiles" {
			continue
		}

		for _, rf := range group.ChildElements() {
			if rf.Tag == "rootfile" {
				out = append(out, rf)
			}
		}
	}

	return out
}

func (f *File) parsePackage() (*pkgDoc, error) {
	data, err := f.read(f.pkg, maxPackageSize)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.path, err)
	}

	pkg, err := parsePackage(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", f.path, f.pkg, err)
	}

	return pkg, nil
}

// lookup finds the entry a URL path names. OCF paths are URLs, so the
// percent-decoded name comes first. Some producers write "%20" into the entry
// name itself, so the name as written is the fallback.
func (f *File) lookup(p string) (string, bool) {
	names := entryNames(p)
	for _, name := range names {
		if f.has(name) {
			return name, true
		}
	}

	return names[0], false
}

// resolve turns an href relative to dir into an entry name (§5.9.1). The
// percent-decoded name wins unless only the name as written exists.
func (f *File) resolve(dir, href string) string {
	ref, _, _ := strings.Cut(collapse(href), "#")
	if ref == "" {
		return ""
	}

	name, _ := f.lookup(path.Join(dir, ref))

	return name
}

// entryNames returns every entry name a URL path may stand for, for matching
// against an entry the archive need not hold.
func entryNames(p string) []string {
	if dec, err := url.PathUnescape(p); err == nil && dec != p {
		return []string{dec, p}
	}

	return []string{p}
}

// reopen points f at the file now at its path. Save calls it after renaming
// the new archive over the old one.
func (f *File) reopen() error {
	n, err := OpenFile(f.path)
	if err != nil {
		return err
	}

	if f.owned {
		f.file.Close()
	}

	*f = *n

	return nil
}
