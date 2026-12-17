package epub_test

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
)

// The guide is the only pointer to this cover page, since the spine opens on
// a chapter.
func TestSetCoverRefitsTheGuideCoverPage(t *testing.T) {
	opf := `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">x</dc:identifier></metadata>
<manifest>
<item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>
<item id="ch1" href="chapter1.xhtml" media-type="application/xhtml+xml"/>
<item id="page" href="titlepage.xhtml" media-type="application/xhtml+xml"/>
</manifest>
<spine><itemref idref="ch1"/><itemref idref="page"/></spine>
<guide><reference type="Cover" href="titlepage.xhtml"/></guide>
</package>`
	page := `<html xmlns="http://www.w3.org/1999/xhtml"><head><style><![CDATA[
div > img { width: 100%; }
]]></style></head><body><div><img src="cover.png" width="4" height="4" alt=""/></div></body></html>`

	b, _ := edit(t, "3.0", "", map[string]string{
		"OEBPS/content.opf":     opf,
		"OEBPS/chapter1.xhtml":  `<html xmlns="http://www.w3.org/1999/xhtml"><body/></html>`,
		"OEBPS/titlepage.xhtml": page,
	}, func(b *epub.Book) { epubtest.Must(t, b.SetCover(epubtest.PNG(8, 6))) })

	got := entry(t, b, "OEBPS/titlepage.xhtml")
	if !strings.Contains(got, `width="8"`) || !strings.Contains(got, `height="6"`) {
		t.Errorf("cover page img not refitted to 8×6:\n%s", got)
	}

	if !strings.Contains(got, "<![CDATA[") || strings.Contains(got, "&gt;") {
		t.Errorf("the stylesheet's CDATA was re-encoded:\n%s", got)
	}
}

// The spine is where a cover page is looked for when the guide names none.
func TestSetCoverWithoutASpine(t *testing.T) {
	for name, spine := range map[string]string{"no spine": "", "empty spine": "<spine/>"} {
		t.Run(name, func(t *testing.T) {
			opf := strings.Replace(epubtest.OPF("3.0", ""), `<spine toc="ncx"><itemref idref="page"/></spine>`, spine, 1)

			b, _ := edit(t, "3.0", "", map[string]string{"OEBPS/content.opf": opf},
				func(b *epub.Book) { epubtest.Must(t, b.SetCover(epubtest.PNG(8, 6))) })

			if c, err := b.Cover(); err != nil || !bytes.Equal(c, epubtest.PNG(8, 6)) {
				t.Errorf("cover not replaced: %v", err)
			}
		})
	}
}

func TestNCXFollowsTitleAndAuthorEdits(t *testing.T) {
	b, _ := edit(t, "3.0", `<dc:title>Old</dc:title>`, nil, func(b *epub.Book) { b.Title = "New Title" })
	if got := ncxTexts(t, b, "docTitle"); !slices.Equal(got, []string{"New Title"}) {
		t.Errorf("after a title-only edit, docTitle = %q", got)
	}

	b, _ = edit(t, "3.0", `<dc:creator>Old</dc:creator>`, nil, func(b *epub.Book) {
		b.Authors = []epub.Author{{Name: "Ann"}, {Name: "Bo"}, {Name: "Cy"}}
	})

	if got, want := ncxTexts(t, b, "docAuthor"), []string{"Ann", "Bo", "Cy"}; !slices.Equal(got, want) {
		t.Errorf("docAuthor = %q, want %q", got, want)
	}

	// The NCX content model puts navMap after every docAuthor.
	var tags []string
	for _, el := range ncxDoc(t, b).ChildElements() {
		tags = append(tags, el.Tag)
	}

	if want := []string{"head", "docTitle", "docAuthor", "docAuthor", "docAuthor", "navMap"}; !slices.Equal(tags, want) {
		t.Errorf("ncx children = %q, want %q", tags, want)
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

// A repeat is placed once, at its first position, since placing it again
// would move it to the end.
func TestAuthorEditReusesCreatorsAndPlacesARepeatOnce(t *testing.T) {
	b, _ := edit(t, "3.0", `<dc:creator>Jane Doe</dc:creator><dc:creator>Old Coauthor</dc:creator>`, nil,
		func(b *epub.Book) {
			b.Authors = []epub.Author{{Name: "Jane Doe"}, {Name: "New Person"}, {Name: "Jane Doe"}}
		})

	var names []string
	for _, a := range b.Authors {
		names = append(names, a.Name)
	}

	if want := []string{"Jane Doe", "New Person"}; !slices.Equal(names, want) {
		t.Errorf("authors = %q, want %q", names, want)
	}
}

// Save hands the Book the rewritten file, so a second save lands in the same
// file without the Book being reopened.
func TestBookStaysUsableAfterSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("Old", "A"), nil))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	for _, title := range []string{"First", "Second"} {
		b.Title = title
		epubtest.Must(t, b.Save())
	}

	reopened, err := epub.Open(p)
	epubtest.Must(t, err)

	defer reopened.Close()

	if reopened.Title != "Second" {
		t.Errorf("title on disk = %q, want Second", reopened.Title)
	}
}

// §5.5.2 makes an empty value invalid and says no more. Writing into the first
// empty element, rather than adding one, is ours.
func TestEmptyElementIsWrittenInPlace(t *testing.T) {
	b, opf := edit(t, "3.0", `<dc:description>   </dc:description><dc:description></dc:description>`, nil,
		func(b *epub.Book) { b.Description = "New." })

	if n := strings.Count(opf, "<dc:description"); n != 2 {
		t.Errorf("description elements = %d, want the two the file had:\n%s", n, opf)
	}

	if b.Description != "New." {
		t.Errorf("description = %q, want New.", b.Description)
	}
}

// The read matches file-as by local name, so a write that added opf:file-as
// beside a bare file-as would leave the stale one for the next read.
func TestUnprefixedFileAsIsUpdatedNotDuplicated(t *testing.T) {
	b, opf := edit(t, "2.0", `<dc:creator opf:role="aut" file-as="Stale, Name">Ann Rand</dc:creator>`, nil,
		func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann Rand", SortName: "Rand, Ann"}} })

	if n := strings.Count(opf, "file-as="); n != 1 {
		t.Errorf("file-as attributes = %d, want 1:\n%s", n, opf)
	}

	if len(b.Authors) != 1 || b.Authors[0].SortName != "Rand, Ann" {
		t.Errorf("authors = %+v, want one sorting as Rand, Ann", b.Authors)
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

func ncxDoc(t *testing.T, b *epub.Book) *etree.Element {
	t.Helper()

	doc := etree.NewDocument()
	epubtest.Must(t, doc.ReadFromString(entry(t, b, "OEBPS/toc.ncx")))

	return doc.Root()
}

func ncxTexts(t *testing.T, b *epub.Book, tag string) []string {
	t.Helper()

	var out []string
	for _, el := range ncxDoc(t, b).SelectElements(tag) {
		out = append(out, el.SelectElement("text").Text())
	}

	return out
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

func entry(t *testing.T, b *epub.Book, name string) string {
	t.Helper()

	data, err := b.ReadEntry(name)
	epubtest.Must(t, err)

	return string(data)
}
