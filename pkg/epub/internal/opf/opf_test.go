package opf_test

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/opf"
)

func parse(t *testing.T, data []byte) *opf.Package {
	t.Helper()

	o, err := opf.Parse(data)
	if err != nil {
		t.Fatal(err)
	}

	return o
}

func TestApply(t *testing.T) {
	doc := []byte(`<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf">
<metadata><dc:title xmlns:dc="http://purl.org/dc/elements/1.1/">Old</dc:title></metadata>
</package>`)

	if out, err := parse(t, doc).Apply(func(p *opf.Package) { p.SetTitle(nil, nil) }); err != nil || out != nil {
		t.Errorf("an Apply that changes nothing = %q, %v, want nil", out, err)
	}

	title := "New"

	out, err := parse(t, doc).Apply(func(p *opf.Package) {
		p.SetTitle(&title, nil)
		p.SetAuthors([]opf.Author{{Name: "Alice", SortName: "A, Alice"}})
	})
	if err != nil {
		t.Fatal(err)
	}

	if m := parse(t, out).Metadata(""); m.Title != "New" || len(m.Authors) != 1 || m.Authors[0] != (opf.Author{Name: "Alice", SortName: "A, Alice"}) {
		t.Errorf("after Apply: %+v", m)
	}
}
