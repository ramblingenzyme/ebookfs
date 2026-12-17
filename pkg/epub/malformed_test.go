package epub_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
)

func TestOpenRejects(t *testing.T) {
	container := func(body string) string {
		return `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles>` + body + `</rootfiles></container>`
	}

	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"not zip":          {[]byte("plain"), epub.ErrNotEpub},
		"no mimetype":      {epubtest.Bytes("", map[string]string{"mimetype": ""}), epub.ErrNotEpub},
		"wrong mimetype":   {epubtest.Bytes("", map[string]string{"mimetype": "application/zip"}), epub.ErrNotEpub},
		"no container":     {epubtest.Bytes("", map[string]string{"META-INF/container.xml": ""}), epub.ErrContainer},
		"no rootfile":      {epubtest.Bytes("", map[string]string{"META-INF/container.xml": container("")}), epub.ErrNoRootfile},
		"missing rootfile": {epubtest.Bytes("", map[string]string{"META-INF/container.xml": container(`<rootfile full-path="nope.opf" media-type="application/oebps-package+xml"/>`)}), epub.ErrRootfileMissing},
		"bad package":      {epubtest.Bytes("<package", nil), nil},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "b.epub")
			epubtest.Write(t, p, tc.data)

			_, err := epub.Open(p)
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}

	if _, err := epub.Open(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
}

// Several rootfiles, of which only a later one exists, as some Kobo files do.
func TestOpenPicksFirstExistingRootfile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T"), map[string]string{"META-INF/container.xml": `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="gone.opf" media-type="application/oebps-package+xml"/><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`}))

	f, err := epub.OpenFile(p)
	if err != nil || f.PackagePath() != "OEBPS/content.opf" {
		t.Fatal(err, f)
	}

	if f.Size("OEBPS/cover.png") == 0 || f.Size("nope") != 0 {
		t.Error("Size")
	}

	if f.Close() != nil || !f.Closed() || !errors.Is(f.Close(), epub.ErrClosed) {
		t.Error("Close")
	}

	if _, err := f.ReadEntry("mimetype"); !errors.Is(err, epub.ErrClosed) {
		t.Error("ReadEntry after Close", err)
	}

	if _, err := f.ReadAt(make([]byte, 1), 0); !errors.Is(err, epub.ErrClosed) || f.Size("mimetype") != 0 {
		t.Error("ReadAt after Close", err)
	}
}

// An entry's declared size is whatever the file claims, so the caps apply to
// that claim before anything is decompressed.
func TestSizeCaps(t *testing.T) {
	lie := func(raw []byte, name string, size uint64) []byte {
		src, _ := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))

		var buf bytes.Buffer

		zw := zip.NewWriter(&buf)

		for _, f := range src.File {
			h := f.FileHeader
			if f.Name == name {
				h.UncompressedSize64 = size
			}

			w, err := zw.CreateRaw(&h)
			r, _ := f.OpenRaw()

			if err == nil {
				_, err = io.Copy(w, r)
			}

			if err != nil {
				t.Fatal(err)
			}
		}

		zw.Close()

		return buf.Bytes()
	}
	dir := t.TempDir()
	raw := epubtest.Bytes(epubtest.Simple("T"), nil)

	epubtest.Write(t, filepath.Join(dir, "cover.epub"), lie(raw, "OEBPS/cover.png", 64<<20))

	b, err := epub.Open(filepath.Join(dir, "cover.epub"))
	epubtest.Must(t, err)

	if _, err := b.Cover(); err == nil {
		t.Error("oversized cover decompressed")
	}

	b.Close()

	epubtest.Write(t, filepath.Join(dir, "opf.epub"), lie(raw, "OEBPS/content.opf", 20<<20))

	if _, err := epub.Open(filepath.Join(dir, "opf.epub")); err == nil {
		t.Error("oversized package document opened")
	}
}

// An NCX that will not parse is left stale rather than blocking the edit; the
// package document is the one that counts.
func TestSaveSkipsBrokenNCX(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T", "A"), map[string]string{"OEBPS/toc.ncx": "<ncx"}))

	b, _ := epub.Open(p)
	defer b.Close()

	b.Title = "New"
	if err := b.Save(); err != nil || b.Title != "New" {
		t.Fatal(err)
	}
}

// An EPUB is untrusted input, so no corruption of its XML may panic, on open
// or on a save that edits every field. Each token start of each document is
// overwritten in turn, and the document cut short there.
func TestCorruptionNeverPanics(t *testing.T) {
	if testing.Short() {
		t.Skip("byte-level corruption sweep is expensive; run without -short")
	}

	png := epubtest.PNG(2, 2)

	for version, opf := range map[string]string{"2.0": epubtest.OPF("2.0", meta2), "3.0": epubtest.OPF("3.0", meta3)} {
		whole := epubtest.Bytes(opf, nil)
		zr, err := zip.NewReader(bytes.NewReader(whole), int64(len(whole)))
		epubtest.Must(t, err)

		for _, name := range []string{"META-INF/container.xml", "OEBPS/content.opf", "OEBPS/toc.ncx", "OEBPS/cover.xhtml"} {
			rc, _ := zr.Open(name)
			good, _ := io.ReadAll(rc)
			rc.Close()

			t.Run(version+" "+name, func(t *testing.T) {
				t.Parallel()
				sweep(t, opf, name, good, png)
			})
		}
	}
}

// The manifest still declares the NCX, but the archive lacks it.
func TestTitleEditSavesWithoutTheDeclaredNCX(t *testing.T) {
	b, _ := edit(t, "3.0", `<dc:title>Old</dc:title>`, map[string]string{"OEBPS/toc.ncx": ""},
		func(b *epub.Book) { b.Title = "New" })

	if b.Title != "New" {
		t.Errorf("title = %q, want New", b.Title)
	}
}

func TestOpenRejectsAContainerWithNoPackageRootfile(t *testing.T) {
	container := `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles>` +
		`<rootfile full-path="OEBPS/content.opf" media-type="application/x-something-else"/></rootfiles></container>`

	err := open(t, epubtest.Simple("T"), map[string]string{"META-INF/container.xml": container})
	if !errors.Is(err, epub.ErrNoRootfile) {
		t.Errorf("Open err = %v, want ErrNoRootfile", err)
	}
}

// Open reads mimetype and trims its whitespace padding, so without the 32 MiB
// entry cap this file opens after inflating every byte.
func TestOpenRefusesAMimetypeOverTheCap(t *testing.T) {
	padded := "application/epub+zip" + string(bytes.Repeat([]byte(" "), 32<<20+1))

	err := open(t, epubtest.Simple("T"), map[string]string{"mimetype": padded})
	if !errors.Is(err, epub.ErrTooLarge) {
		t.Errorf("Open err = %v, want ErrTooLarge", err)
	}
}

func TestDuplicateZipEntry(t *testing.T) {
	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)

	write := func(name string, data []byte) {
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}

	write("mimetype", []byte("application/epub+zip"))
	write("META-INF/container.xml", []byte(`<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	write("OEBPS/content.opf", []byte(epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>Old</dc:title>`)))
	write("OEBPS/content.opf", []byte("duplicate"))
	write("OEBPS/cover.png", epubtest.PNG(4, 4))
	write("OEBPS/toc.ncx", []byte(`<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><head/><docTitle><text>old</text></docTitle><navMap/></ncx>`))
	write("OEBPS/cover.xhtml", []byte(`<html xmlns="http://www.w3.org/1999/xhtml"><body/></html>`))
	zw.Close()

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, buf.Bytes())

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	b.Title = "New"
	epubtest.Must(t, b.Save())
	b.Close()

	zr, err := zip.OpenReader(p)
	epubtest.Must(t, err)

	defer zr.Close()

	var opfs []string

	for _, f := range zr.File {
		if f.Name == "OEBPS/content.opf" {
			rc, _ := f.Open()
			data, _ := io.ReadAll(rc)
			rc.Close()

			opfs = append(opfs, string(data))
		}
	}

	if len(opfs) != 2 {
		t.Fatalf("expected 2 content.opf entries, got %d", len(opfs))
	}

	if !strings.Contains(opfs[0], ">New<") {
		t.Errorf("first entry not replaced:\n%s", opfs[0])
	}

	if opfs[1] != "duplicate" {
		t.Errorf("second entry changed: %q", opfs[1])
	}
}

func TestMaxEntrySizeBoundary(t *testing.T) {
	raw := epubtest.Bytes(epubtest.Simple("T"), nil)

	for _, tc := range []struct {
		name string
		size uint64
		fail bool
	}{
		{"exactly at limit", 32 << 20, false},
		{"one over limit", (32 << 20) + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, _ := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))

			var buf bytes.Buffer

			zw := zip.NewWriter(&buf)

			for _, f := range src.File {
				h := f.FileHeader
				if f.Name == "OEBPS/cover.png" {
					h.UncompressedSize64 = tc.size
				}

				w, err := zw.CreateRaw(&h)
				if err != nil {
					t.Fatal(err)
				}

				r, _ := f.OpenRaw()
				if _, err := io.Copy(w, r); err != nil {
					t.Fatal(err)
				}
			}

			zw.Close()

			p := filepath.Join(t.TempDir(), "b.epub")
			epubtest.Write(t, p, buf.Bytes())

			b, err := epub.Open(p)
			epubtest.Must(t, err)

			defer b.Close()

			_, err = b.Cover()
			if tc.fail {
				if err == nil || !strings.Contains(err.Error(), "over the") {
					t.Errorf("expected size-limit rejection, got: %v", err)
				}
			} else if err != nil && strings.Contains(err.Error(), "over the") {
				t.Errorf("entry at limit rejected by size check: %v", err)
			}
		})
	}
}

func TestMaxPackageSizeBoundary(t *testing.T) {
	raw := epubtest.Bytes(epubtest.Simple("T"), nil)

	for _, tc := range []struct {
		name string
		size uint64
		fail bool
	}{
		{"exactly at limit", 16 << 20, false},
		{"one over limit", (16 << 20) + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, _ := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))

			var buf bytes.Buffer

			zw := zip.NewWriter(&buf)

			for _, f := range src.File {
				h := f.FileHeader
				if f.Name == "OEBPS/content.opf" {
					h.UncompressedSize64 = tc.size
				}

				w, err := zw.CreateRaw(&h)
				if err != nil {
					t.Fatal(err)
				}

				r, _ := f.OpenRaw()
				if _, err := io.Copy(w, r); err != nil {
					t.Fatal(err)
				}
			}

			zw.Close()

			p := filepath.Join(t.TempDir(), "b.epub")
			epubtest.Write(t, p, buf.Bytes())

			_, err := epub.Open(p)
			if tc.fail {
				if err == nil || !strings.Contains(err.Error(), "over the") {
					t.Errorf("expected package-size rejection, got: %v", err)
				}
			} else if err != nil && strings.Contains(err.Error(), "over the") {
				t.Errorf("package at limit rejected by size check: %v", err)
			}
		})
	}
}

func TestNotEpubWrapping(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, []byte("PK\x03\x04garbage"))

	_, err := epub.Open(p)
	if err == nil {
		t.Fatal("no error on garbage zip")
	}

	if !strings.Contains(err.Error(), "not a valid epub") {
		t.Errorf("garbage zip not wrapped in ErrNotEpub: %v", err)
	}
}

func sweep(t *testing.T, opf, name string, good, png []byte) {
	p := filepath.Join(t.TempDir(), "b.epub")

	for _, i := range epubtest.TokenStarts(good, epubtest.XMLBreaks) {
		for _, c := range []string{"<", `"`, "x", ""} {
			doc := string(good[:i]) + c + string(good[min(i+1, len(good)):])
			if c == "" {
				doc = string(good[:i])
			}

			data := epubtest.Stored(opf, map[string]string{name: doc})
			if name == "OEBPS/content.opf" {
				data = epubtest.Stored(doc, nil)
			}

			epubtest.Write(t, p, data)

			if b, err := epub.Open(p); err == nil {
				b.Title, b.Authors, b.Series = "T", []epub.Author{{Name: "N", SortName: "S"}}, &epub.Series{Name: "S", Index: "1"}
				b.Contributors = []epub.Contributor{{Name: "C", Role: "edt"}}
				_ = b.SetCover(png)
				_ = b.Save() // either outcome is fine; only a panic fails
				b.Close()
			}
		}
	}
}

func open(t *testing.T, opf string, extra map[string]string) error {
	t.Helper()

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, extra))

	b, err := epub.Open(p)
	if err == nil {
		b.Close()
	}

	return err
}
