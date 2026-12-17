// Package epubtest builds epub files for tests.
package epubtest

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
)

// OPF returns a package document of the given version ("2.0" or "3.0") with
// metadata as the body of <metadata>. The manifest holds a PNG cover, a cover
// page that shows it, and an NCX, all of which Bytes supplies.
func OPF(version, metadata string) string {
	cover := `<meta name="cover" content="cover"/>`
	props := ""

	if version != "2.0" {
		cover, props = "", ` properties="cover-image"`
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="%s" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
%s%s</metadata>
<manifest>
<item id="cover" href="cover.png" media-type="image/png"%s/>
<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
<item id="page" href="cover.xhtml" media-type="application/xhtml+xml"/>
</manifest>
<spine toc="ncx"><itemref idref="page"/></spine>
</package>`, version, metadata, cover, props)
}

// Simple returns an EPUB 3 package document with a title and authors.
func Simple(title string, authors ...string) string {
	var m strings.Builder

	fmt.Fprintf(&m, "<dc:identifier id=\"uid\">urn:uuid:%x</dc:identifier>\n<dc:title>%s</dc:title>\n<dc:language>en</dc:language>\n", title, title)

	for _, a := range authors {
		fmt.Fprintf(&m, "<dc:creator>%s</dc:creator>\n", a)
	}

	return OPF("3.0", m.String())
}

// PNG returns a w×h PNG image.
func PNG(w, h int) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		panic(err)
	}

	return b.Bytes()
}

// cover is the image Bytes stores at OEBPS/cover.png, encoded once since
// every epub a test builds carries it.
var cover = string(PNG(4, 4))

// Bytes returns an epub whose package document is OEBPS/content.opf. Entries
// in extra are added after the defaults, or replace one of the same name; an
// empty value drops the default.
func Bytes(opf string, extra map[string]string) []byte {
	return build(opf, extra, zip.Deflate)
}

// Stored is Bytes without compression. A test that builds thousands of epubs
// spends about 40% of its time deflating otherwise.
func Stored(opf string, extra map[string]string) []byte {
	return build(opf, extra, zip.Store)
}

func build(opf string, extra map[string]string, method uint16) []byte {
	entries := []string{"mimetype", "META-INF/container.xml", "OEBPS/content.opf", "OEBPS/cover.png", "OEBPS/toc.ncx", "OEBPS/cover.xhtml"}
	data := map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OEBPS/content.opf":      opf,
		"OEBPS/cover.png":        cover,
		"OEBPS/toc.ncx":          `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><head/><docTitle><text>old</text></docTitle><docAuthor><text>old</text></docAuthor><navMap/></ncx>`,
		"OEBPS/cover.xhtml":      `<html xmlns="http://www.w3.org/1999/xhtml"><body><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><image width="4" height="4" href="cover.png"/></svg></body></html>`,
	}

	for name, v := range extra {
		if _, ok := data[name]; !ok {
			entries = append(entries, name)
		}

		data[name] = v
	}

	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)

	for _, name := range entries {
		if data[name] == "" {
			continue
		}

		m := method
		if name == "mimetype" {
			m = zip.Store
		}

		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: m})
		if err == nil {
			_, err = w.Write([]byte(data[name]))
		}

		if err != nil {
			panic(err)
		}
	}

	if err := zw.Close(); err != nil {
		panic(err)
	}

	return buf.Bytes()
}

// Write writes data, such as Bytes returns, to path.
func Write(t testing.TB, path string, data []byte) {
	t.Helper()
	Must(t, os.WriteFile(path, data, 0o644))
}

// EnforcesPermissions reports whether file modes restrict this process. Root
// ignores them, so a read-only directory refuses it nothing.
func EnforcesPermissions(t testing.TB) bool {
	t.Helper()

	if os.Geteuid() == 0 {
		t.Log("running as root, which ignores file modes; skipping read-only checks")
		return false
	}

	return true
}

// Must fails the test with err unless it is nil.
func Must(t testing.TB, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

// The bytes that end a token, for TokenStarts. PDFBreaks is the whitespace and
// delimiter characters of ISO 32000-1 §7.2.2.
const (
	XMLBreaks = "<>\"'=/&;: \t\r\n"
	PDFBreaks = "()<>[]{}/% \t\r\n\f\x00"
)

// TokenStarts returns the offsets a corruption sweep tries in b: each byte in
// breaks and each byte after one. A byte inside a token sends a parser down
// the same path as the token's first byte, so sweeping it adds only run time.
func TokenStarts(b []byte, breaks string) []int {
	var at []int

	for i, c := range b {
		if i == 0 || strings.IndexByte(breaks, c) >= 0 || strings.IndexByte(breaks, b[i-1]) >= 0 {
			at = append(at, i)
		}
	}

	return at
}
