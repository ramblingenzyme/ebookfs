package epub_test

import (
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
)

// edit writes an epub of the given version and metadata, applies change, saves
// and returns the reopened book and its package document.
func edit(t *testing.T, version, meta string, extra map[string]string, change func(*epub.Book)) (*epub.Book, string) {
	t.Helper()

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF(version, meta), extra))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	change(b)
	epubtest.Must(t, b.Save())
	b.Close()

	b, err = epub.Open(p)
	epubtest.Must(t, err)
	t.Cleanup(func() { b.Close() })

	opf, err := b.ReadEntry(b.PackagePath())
	epubtest.Must(t, err)

	return b, string(opf)
}
