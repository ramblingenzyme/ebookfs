package epub_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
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
		"not zip":             {[]byte("plain"), epub.ErrNotEpub},
		"garbage zip":         {[]byte("PK\x03\x04garbage"), epub.ErrNotEpub},
		"no package rootfile": {epubtest.Bytes("", map[string]string{"META-INF/container.xml": container(`<rootfile full-path="OEBPS/content.opf" media-type="application/x-something-else"/>`)}), epub.ErrNoRootfile},
		"no mimetype":         {epubtest.Bytes("", map[string]string{"mimetype": ""}), epub.ErrNotEpub},
		"wrong mimetype":      {epubtest.Bytes("", map[string]string{"mimetype": "application/zip"}), epub.ErrNotEpub},
		"no container":        {epubtest.Bytes("", map[string]string{"META-INF/container.xml": ""}), epub.ErrContainer},
		"no rootfile":         {epubtest.Bytes("", map[string]string{"META-INF/container.xml": container("")}), epub.ErrNoRootfile},
		"missing rootfile":    {epubtest.Bytes("", map[string]string{"META-INF/container.xml": container(`<rootfile full-path="nope.opf" media-type="application/oebps-package+xml"/>`)}), epub.ErrRootfileMissing},
		"bad package":         {epubtest.Bytes("<package", nil), nil},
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

// An entry is capped at 32 MiB and the package document at 16 MiB. A declared
// size is whatever the file claims, so the caps apply to that claim before
// anything is decompressed.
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
	raw := epubtest.Bytes(epubtest.Simple("T"), nil)

	for _, tc := range []struct {
		entry string
		size  uint64
		over  bool
	}{
		{"OEBPS/cover.png", 32 << 20, false},
		{"OEBPS/cover.png", 32<<20 + 1, true},
		{"OEBPS/content.opf", 16 << 20, false},
		{"OEBPS/content.opf", 16<<20 + 1, true},
	} {
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, lie(raw, tc.entry, tc.size))

		b, err := epub.Open(p)
		if err == nil {
			_, err = b.Cover()
			b.Close()
		}

		if got := errors.Is(err, epub.ErrTooLarge); got != tc.over {
			t.Errorf("%s declaring %d bytes: %v", tc.entry, tc.size, err)
		}
	}

	// Open trims mimetype's padding, so without the cap this file opens after
	// inflating every byte.
	padded := "application/epub+zip" + strings.Repeat(" ", 32<<20+1)
	if err := open(t, epubtest.Simple("T"), map[string]string{"mimetype": padded}); !errors.Is(err, epub.ErrTooLarge) {
		t.Errorf("padded mimetype: %v", err)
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

// EPUB 3.3 §3.9 allows only UTF-8 and UTF-16, but some shipped files label
// UTF-8 as Latin-1. An edit corrects the label.
func TestDeclaredEncoding(t *testing.T) {
	for name, tc := range map[string]struct{ label, rights, want string }{
		"UTF-8 as Latin-1":      {"iso-8859-1", "\u00a9 Calvino", "\u00a9 Calvino"},
		"UTF-8 as Windows-1252": {"Windows-1252", "\u00a9 Calvino", "\u00a9 Calvino"},
		"Latin-1":               {"iso-8859-1", "\xa9 Calvino", ""},
		"UTF-8 as GBK":          {"gbk", "\u00a9 Calvino", ""},
	} {
		t.Run(name, func(t *testing.T) {
			opf := epubtest.OPF("2.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title><dc:rights>`+tc.rights+`</dc:rights>`)
			p := filepath.Join(t.TempDir(), "b.epub")
			epubtest.Write(t, p, epubtest.Bytes(strings.Replace(opf, "UTF-8", tc.label, 1), nil))

			b, err := epub.Open(p)
			if tc.want == "" {
				if err == nil {
					t.Fatalf("opened with rights %q", b.Rights)
				}

				return
			}

			epubtest.Must(t, err)

			if b.Rights != tc.want {
				t.Errorf("rights = %q, want %q", b.Rights, tc.want)
			}

			b.Title = "New"
			epubtest.Must(t, b.Save())
			b.Close()

			b, err = epub.Open(p)
			epubtest.Must(t, err)

			defer b.Close()

			saved, err := b.ReadEntry(b.PackagePath())
			epubtest.Must(t, err)

			if b.Rights != tc.want || !strings.HasPrefix(string(saved), `<?xml version="1.0" encoding="UTF-8"?>`) {
				t.Errorf("after an edit: rights = %q in\n%s", b.Rights, saved)
			}
		})
	}
}

// A broken or missing NCX is left as it is, and the edit still saves.
func TestTitleEditSavesPastABadNCX(t *testing.T) {
	for name, ncx := range map[string]string{"unparseable": "<ncx", "missing": ""} {
		b, _ := edit(t, "3.0", `<dc:title>Old</dc:title><dc:creator>A</dc:creator>`, map[string]string{"OEBPS/toc.ncx": ncx}, func(b *epub.Book) { b.Title = "New" })

		if b.Title != "New" {
			t.Errorf("%s NCX: title = %q, want New", name, b.Title)
		}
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

// Some epub tools deflate their directory entries, which leaves each holding
// an empty stream two bytes long. archive/zip refuses to write those bytes.
func TestSaveKeepsADeflatedDirectoryEntry(t *testing.T) {
	raw := epubtest.Bytes(epubtest.Simple("Old", "A"), nil)
	src, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	epubtest.Must(t, err)

	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)
	for _, f := range src.File {
		epubtest.Must(t, zw.Copy(f))
	}

	emptyDeflate := []byte{3, 0}

	// Named as a file and renamed below, since archive/zip will not write one.
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "images_", Method: zip.Deflate, CompressedSize64: uint64(len(emptyDeflate))})
	epubtest.Must(t, err)

	_, err = w.Write(emptyDeflate)
	epubtest.Must(t, err)
	epubtest.Must(t, zw.Close())

	path := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, path, bytes.ReplaceAll(buf.Bytes(), []byte("images_"), []byte("images/")))

	b, err := epub.Open(path)
	epubtest.Must(t, err)

	defer b.Close()

	b.Title = "New"
	epubtest.Must(t, b.Save())

	saved, err := zip.OpenReader(path)
	epubtest.Must(t, err)

	defer saved.Close()

	if !slices.ContainsFunc(saved.File, func(f *zip.File) bool { return f.Name == "images/" }) {
		t.Error("the save dropped the directory entry")
	}
}
