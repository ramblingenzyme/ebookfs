package epub_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
)

func TestOpenFindsThePackage(t *testing.T) {
	container := func(rootfile string) map[string]string {
		return map[string]string{"META-INF/container.xml": `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles>` +
			rootfile + `</rootfiles></container>`}
	}

	packagePath := func(opf string, extra map[string]string) string {
		f, err := epub.OpenFile(writeSpecEpub(t, opf, extra))
		if err != nil {
			return err.Error()
		}
		defer f.Close()

		return f.PackagePath()
	}

	// A wrongly labelled rootfile is still the package when its path exists.
	// Accepting it is ours; OCF 3.3 §4.2.6.3.1 requires the media type.
	if got := packagePath(epubtest.Simple("T"), container(`<rootfile full-path="OEBPS/content.opf" media-type="text/plain"/>`)); got != "OEBPS/content.opf" {
		t.Errorf("wrong media type: %s", got)
	}

	// full-path is a URL (OCF 3.3 §4.2.6.3.1), so %20 names an entry with a space.
	extra := container(`<rootfile full-path="OEBPS/my%20book.opf" media-type="application/oebps-package+xml"/>`)
	extra["OEBPS/my book.opf"] = epubtest.Simple("T")

	if got := packagePath("", extra); got != "OEBPS/my book.opf" {
		t.Errorf("percent-encoded path: %s", got)
	}

	if _, err := epub.Open(writeSpecEpub(t, epubtest.Simple("T"), map[string]string{"META-INF/container.xml": "not xml <"})); err == nil {
		t.Error("opened with a container.xml that is not XML")
	}
}

// encryption.xml decides which entries Save may rewrite, so one too large to
// read refuses the save rather than being skipped.
func TestSaveRefusesAnOversizedEncryptionFile(t *testing.T) {
	big := "<encryption>" + strings.Repeat(" ", 32<<20+1) + "</encryption>"

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Stored(epubtest.Simple("T"), map[string]string{"META-INF/encryption.xml": big}))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	b.Title = "New"
	if err := b.Save(); !errors.Is(err, epub.ErrTooLarge) {
		t.Errorf("Save = %v, want ErrTooLarge", err)
	}
}

// A rewritten entry keeps its compression method and modification time, as a
// copied one does. mimetype is the exception (OCF 3.3 §4.3.3).
func TestSaveKeepsEntryMethodsAndTimes(t *testing.T) {
	when := time.Date(2011, 5, 6, 7, 8, 10, 0, time.UTC)
	raw := epubtest.Bytes(epubtest.Simple("T", "A"), nil)
	src, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	epubtest.Must(t, err)

	method := map[string]uint16{}

	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)

	for i, f := range src.File {
		// Alternate methods so a rewrite falling back to a default shows.
		method[f.Name] = []uint16{zip.Store, zip.Deflate}[i%2]

		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: method[f.Name], Modified: when})
		epubtest.Must(t, err)

		rc, err := f.Open()
		epubtest.Must(t, err)

		_, err = io.Copy(w, rc)
		epubtest.Must(t, err)
		rc.Close()
	}

	epubtest.Must(t, zw.Close())

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, buf.Bytes())

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	// Rewrites the package document and the NCX, and copies the rest.
	b.Title, b.Authors = "New", []epub.Author{{Name: "B"}}
	epubtest.Must(t, b.Save())
	b.Close()

	zr, err := zip.OpenReader(p)
	epubtest.Must(t, err)

	defer zr.Close()

	for _, f := range zr.File[1:] {
		if f.Method != method[f.Name] || !f.Modified.Equal(when) {
			t.Errorf("%s: method %d modified %v, want %d %v", f.Name, f.Method, f.Modified, method[f.Name], when)
		}
	}
}
