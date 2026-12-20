package pdf_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

// The README's size limits: at most 1000 cross-reference sections are
// followed.
func TestSectionLimit(t *testing.T) {
	sections := func(n int) []byte {
		data := doc{objs: objects("", "/Title (T)", nil), trailer: "/Info 2 0 R"}.bytes()
		s := string(data)
		prev := s[strings.LastIndex(s, "startxref\n")+len("startxref\n"):]
		prev = strings.TrimSuffix(prev, "\n%%EOF\n")

		for range n - 1 {
			xref := len(data)
			data = fmt.Appendf(data, "xref\n0 0\ntrailer\n<</Size 4/Root 1 0 R/Info 2 0 R/Prev %s>>\nstartxref\n%d\n%%%%EOF\n", prev, xref)
			prev = fmt.Sprint(xref)
		}

		return data
	}

	if got := open(t, write(t, sections(1000))).Title; got != "T" {
		t.Errorf("1000 sections: Title = %q", got)
	}

	if _, err := pdf.Open(write(t, sections(1001))); !errors.Is(err, pdf.ErrNotPDF) {
		t.Errorf("1001 sections: err = %v, want ErrNotPDF", err)
	}
}

// The README's size limits: at most 4,194,304 cross-reference entries.
func TestEntryLimit(t *testing.T) {
	data := makeXrefPDF("xref\n0 4194305\n0000000000 65535 f \ntrailer\n<</Size 1/Root 1 0 R>>")
	if _, err := pdf.Open(write(t, data)); !errors.Is(err, pdf.ErrNotPDF) {
		t.Errorf("err = %v, want ErrNotPDF", err)
	}
}

// The README's size limits: a chain of references is followed at most 32
// deep. The dictionary's Title is the head of the chain.
func TestReferenceChainLimit(t *testing.T) {
	chain := func(refs int) string {
		objs := objects("", "/Title 4 0 R", nil)
		for i := range refs - 1 {
			objs = append(objs, fmt.Sprintf("%d 0 R", 5+i))
		}

		return write(t, doc{objs: append(objs, "(Deep)"), trailer: "/Info 2 0 R"}.bytes())
	}

	if got := open(t, chain(32)).Title; got != "Deep" {
		t.Errorf("32 references: Title = %q", got)
	}

	if _, err := pdf.Open(chain(33)); !errors.Is(err, pdf.ErrNotPDF) {
		t.Errorf("33 references: err = %v, want ErrNotPDF", err)
	}
}

// The README's size limits: no stream decodes past 32 MiB. A packet that
// would is unreadable, so the dictionary stands and Save refuses.
func TestStreamDecodeLimit(t *testing.T) {
	bomb := deflate(bytes.Repeat([]byte(" "), 32<<20+1))
	objs := append(objects("/Metadata 4 0 R", "/Title (Dict)", nil), streamObj("/Filter/FlateDecode", bomb))

	b := open(t, write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes()))
	if b.Title != "Dict" {
		t.Errorf("Title = %q", b.Title)
	}

	b.Title = "New"
	if err := b.Save(); !errors.Is(err, pdf.ErrUneditable) {
		t.Errorf("Save err = %v, want ErrUneditable", err)
	}
}

// The README's size limits: a packet nests at most 100 deep. x:xmpmeta,
// rdf:RDF and rdf:Description take three levels.
func TestPacketDepthLimit(t *testing.T) {
	for _, tc := range []struct {
		depth int
		want  string
	}{{97, "Packet"}, {98, "Dict"}} {
		props := "<dc:title>Packet</dc:title>" + strings.Repeat("<u:a>", tc.depth) + strings.Repeat("</u:a>", tc.depth)
		p := write(t, doc{objs: objects("", "/Title (Dict)", packet(props)), trailer: "/Info 2 0 R"}.bytes())

		if got := open(t, p).Title; got != tc.want {
			t.Errorf("depth %d: Title = %q, want %q", tc.depth, got, tc.want)
		}
	}
}
