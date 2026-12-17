package epub_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
)

// OPF 2.0 §2.2: "If the dc-metadata element is used, all dc elements must go
// in dc-metadata and all other metadata elements, if any, must go into
// x-metadata." Adding no wrappers to a file without them is ours.
func TestSpecEditsLandInTheLegacyWrappers(t *testing.T) {
	wrapped := strings.Replace(epubtest.OPF("2.0", ""), "</metadata>",
		`<dc-metadata><dc:title>T</dc:title></dc-metadata><x-metadata/></metadata>`, 1)

	_, opf := edit(t, "2.0", "", map[string]string{"OEBPS/content.opf": wrapped}, func(b *epub.Book) {
		b.Description = "New."
		b.Series = &epub.Series{Name: "Wonderland", Index: "3"}
	})

	md := metadata(t, opf)
	if d := md.FindElement("dc-metadata/description"); d == nil || d.Text() != "New." {
		t.Errorf("description is not inside dc-metadata:\n%s", opf)
	}

	if md.FindElement("x-metadata/meta[@name='calibre:series']") == nil {
		t.Errorf("calibre:series is not inside x-metadata:\n%s", opf)
	}

	for _, p := range []string{"description", "meta[@name='calibre:series']"} {
		if md.FindElement(p) != nil {
			t.Errorf("%s was written loose under <metadata>:\n%s", p, opf)
		}
	}

	_, opf = edit(t, "3.0", "", nil, func(b *epub.Book) { b.Series = &epub.Series{Name: "Wonderland", Index: "3"} })
	if strings.Contains(opf, "x-metadata") {
		t.Errorf("a file without wrappers gained one:\n%s", opf)
	}
}

// XML Namespaces §6.2: default namespaces do not apply to attributes, so
// opf:role and opf:file-as need the prefix declared.
func TestSpecEPUB2AttributesGetADeclaredPrefix(t *testing.T) {
	bare := strings.Replace(epubtest.OPF("2.0", ""), ` xmlns:opf="http://www.idpf.org/2007/opf"`, "", 1)

	b, opf := edit(t, "2.0", "", map[string]string{"OEBPS/content.opf": bare},
		func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann Rand", SortName: "Rand, Ann"}} })

	if !strings.Contains(opf, `xmlns:opf="http://www.idpf.org/2007/opf"`) {
		t.Errorf("no xmlns:opf declaration for the prefixed attributes:\n%s", opf)
	}

	if len(b.Authors) != 1 || b.Authors[0].SortName != "Rand, Ann" {
		t.Errorf("authors = %+v, want one sorting as Rand, Ann", b.Authors)
	}
}

// §5.5.3.2.5: once an authority names the scheme, "EPUB creators MUST associate
// a subject code using the term property", so a reused subject keeps both.
// Placing a repeat once, at its first position, is ours.
func TestSpecSubjectsReconcilePreservesRefinements(t *testing.T) {
	b, opf := edit(t, "3.0", `<dc:subject id="s1">Fiction</dc:subject>
<meta refines="#s1" property="authority">LCSH</meta>
<meta refines="#s1" property="term">fs2009027477</meta>
<dc:subject>Science Fiction</dc:subject>`, nil, func(b *epub.Book) {
		b.Subjects = []string{"Space Opera", "Fiction", "Science Fiction", "Space Opera"}
	})

	if want := []string{"Space Opera", "Fiction", "Science Fiction"}; !slices.Equal(b.Subjects, want) {
		t.Errorf("subjects = %q, want %q", b.Subjects, want)
	}

	md := metadata(t, opf)

	fiction := md.FindElement("subject[text()='Fiction']")
	if fiction == nil || fiction.SelectAttrValue("id", "") == "" {
		t.Fatalf("Fiction lost its element or id:\n%s", opf)
	}

	ref := "#" + fiction.SelectAttrValue("id", "")
	for prop, want := range map[string]string{"authority": "LCSH", "term": "fs2009027477"} {
		if m := md.FindElement("meta[@refines='" + ref + "'][@property='" + prop + "']"); m == nil || m.Text() != want {
			t.Errorf("Fiction's %s refinement lost:\n%s", prop, opf)
		}
	}
}

func metadata(t *testing.T, opf string) *etree.Element {
	t.Helper()

	doc := etree.NewDocument()
	epubtest.Must(t, doc.ReadFromString(opf))

	return doc.Root().SelectElement("metadata")
}
