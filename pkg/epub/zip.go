package epub

import (
	"archive/zip"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strings"

	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/ocf"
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

const (
	mimetypePath  = "mimetype"
	mimetypeValue = "application/epub+zip"
)

// notEpub wraps a malformed-zip error in ErrNotEpub. Other errors, such as a
// missing file or a permission problem, say nothing about the contents and
// pass through unchanged.
func notEpub(path string, err error) error {
	if errors.Is(err, zip.ErrFormat) {
		return fmt.Errorf("%w: %s: %w", ErrNotEpub, path, err)
	}

	return err
}

// archive is the one place entries are looked up by name, so a read and a
// later write always agree on duplicate names, the package document's path,
// and whether an entry exists.
//
// files indexes zr.File without replacing it, since writeTo copies every entry
// in zr.File, duplicates included.
type archive struct {
	zr    *zip.Reader
	files map[string]*zip.File // the first entry of each name
	opf   string
}

// openArchive checks the mimetype before the container, so a zip that is not
// an epub fails with ErrNotEpub rather than ErrContainer.
func openArchive(zr *zip.Reader) (*archive, error) {
	a := &archive{zr: zr, files: make(map[string]*zip.File, len(zr.File))}
	for _, f := range a.zr.File {
		if _, dup := a.files[f.Name]; !dup {
			a.files[f.Name] = f
		}
	}

	if err := a.validate(); err != nil {
		return nil, err
	}

	opf, err := a.metadataPath()
	if err != nil {
		return nil, err
	}

	a.opf = opf

	return a, nil
}

func (a *archive) file(name string) *zip.File { return a.files[name] }

func (a *archive) has(name string) bool { return a.files[name] != nil }

func (a *archive) size(name string) int64 {
	f := a.file(name)
	if f == nil {
		return 0
	}

	return int64(f.UncompressedSize64)
}

// maxEntrySize caps every entry this package decompresses. archive/zip stops
// at an entry's declared size, so checking that size bounds the read. The
// declared size is whatever the file claims, though, and a 4 MB upload can
// declare and inflate to gigabytes.
const maxEntrySize = 32 << 20

// openEntry is the only caller of zip.File.Open, so every read stays under
// maxEntrySize. A direct Open would bypass the cap.
func openEntry(f *zip.File) (io.ReadCloser, error) {
	if f.UncompressedSize64 > maxEntrySize {
		return nil, fmt.Errorf("%w: entry %s declares %d bytes, over the %d-byte limit", ErrTooLarge, f.Name, f.UncompressedSize64, maxEntrySize)
	}

	return f.Open()
}

func (a *archive) read(name string) ([]byte, error) {
	f := a.file(name)
	if f == nil {
		return nil, fmt.Errorf("entry not found in epub: %s", name)
	}

	rc, err := openEntry(f)
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	return io.ReadAll(rc)
}

// validate checks the mimetype entry. calibre only warns about a wrong one,
// but it usually means a zip that is not an epub, such as a .cbz added by
// mistake.
func (a *archive) validate() error {
	if !a.has(mimetypePath) {
		return fmt.Errorf("%w: missing mimetype declaration", ErrNotEpub)
	}

	data, err := a.read(mimetypePath)
	if err != nil {
		return err
	}

	if got := strings.TrimSpace(string(data)); got != mimetypeValue {
		return fmt.Errorf("%w: unexpected mimetype %q", ErrNotEpub, got)
	}

	return nil
}

// metadataPath returns the package document's path, and guarantees the
// archive holds that entry.
//
// Some Kobo epubs list several rootfiles of which only one exists, so it
// returns the first that does.
func (a *archive) metadataPath() (string, error) {
	f := a.file(ocf.ContainerPath)
	if f == nil {
		return "", ErrContainer
	}

	r, err := openEntry(f)
	if err != nil {
		return "", err
	}
	defer r.Close()

	c, err := ocf.NewContainer(r)
	if err != nil {
		return "", err
	}

	paths := c.PackagePaths()
	if len(paths) == 0 {
		return "", ErrNoRootfile
	}

	for _, p := range paths {
		if a.has(p) {
			return p, nil
		}
	}

	return "", ErrRootfileMissing
}

// writeEntry writes data in f's place when replaced, and copies f otherwise.
func writeEntry(zw *zip.Writer, f *zip.File, data []byte, replaced bool) error {
	hdr := &zip.FileHeader{Name: f.Name, Method: f.Method, Modified: f.Modified}
	switch {
	case replaced:
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}

		_, err = w.Write(data)

		return err
	case strings.HasSuffix(f.Name, "/"):
		_, err := zw.CreateHeader(hdr)
		return err
	default:
		return zw.Copy(f)
	}
}

func (a *archive) writeTo(zw *zip.Writer, replace map[string][]byte) error {
	used := make(map[string]bool, len(replace))
	mt := a.file(mimetypePath)

	if mt == nil {
		return fmt.Errorf("%w: missing mimetype declaration", ErrNotEpub)
	}

	if err := writeMimetype(zw, mt); err != nil {
		return err
	}

	for _, f := range a.zr.File {
		if f.Name == mimetypePath {
			continue
		}
		// Matched by the entry itself, not only its name. A zip can hold two
		// entries with one name. The replacement was resolved against one of
		// them, and the other must be copied unchanged.
		data, ok := replace[f.Name]
		ok = ok && a.file(f.Name) == f

		if ok {
			used[f.Name] = true
		}

		if err := writeEntry(zw, f, data, ok); err != nil {
			return err
		}
	}

	for name := range replace {
		if !used[name] {
			return fmt.Errorf("entry not found in epub: %s", name)
		}
	}

	return nil
}

// writeMimetype writes the entry OCF §4.3.3 requires: first, stored, with no
// extra field, and holding exactly the media type. Sniffers read it at fixed
// offsets 30 and 38. validate accepts a padded, deflated or extra-carrying
// entry on read, so a copy would carry that defect into every rewrite.
//
// CreateRaw, since CreateHeader turns Modified into an extra field and streams
// with a data descriptor. The original's DOS timestamp is kept.
func writeMimetype(zw *zip.Writer, orig *zip.File) error {
	data := []byte(mimetypeValue)

	w, err := zw.CreateRaw(&zip.FileHeader{
		Name:               mimetypePath,
		Method:             zip.Store,
		ModifiedTime:       orig.ModifiedTime, //nolint:staticcheck // CreateRaw ignores Modified.
		ModifiedDate:       orig.ModifiedDate, //nolint:staticcheck // CreateRaw ignores Modified.
		CRC32:              crc32.ChecksumIEEE(data),
		CompressedSize64:   uint64(len(data)),
		UncompressedSize64: uint64(len(data)),
	})
	if err != nil {
		return err
	}

	_, err = w.Write(data)

	return err
}

// readEncryption parses META-INF/encryption.xml. It returns nil if the file is
// absent, meaning nothing is encrypted. A malformed file is an error rather
// than "nothing encrypted", since editing a protected entry would corrupt it.
func (a *archive) readEncryption() (*ocf.EncryptionInfo, error) {
	f := a.file(ocf.EncryptionPath)
	if f == nil {
		return nil, nil
	}

	rc, err := openEntry(f)
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	return ocf.NewEncryptionInfo(rc)
}
