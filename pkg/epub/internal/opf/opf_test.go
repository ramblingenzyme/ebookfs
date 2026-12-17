package opf_test

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/opf"
)

func TestSetAndGetAuthors(t *testing.T) {
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf">
  <metadata>
    <dc:title xmlns:dc="http://purl.org/dc/elements/1.1/">T</dc:title>
  </metadata>
</package>`

	o, err := opf.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}

	o.SetAuthors([]opf.Author{{Name: "Alice", SortName: "A, Alice"}})
	got := o.Metadata("").Authors
	if len(got) != 1 || got[0].Name != "Alice" {
		t.Errorf("authors = %v", got)
	}
}

func TestApplyChangesTitle(t *testing.T) {
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf">
  <metadata>
    <dc:title xmlns:dc="http://purl.org/dc/elements/1.1/">Old</dc:title>
  </metadata>
</package>`

	o, err := opf.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}

	newTitle := "New"

	out, err := o.Apply(func(p *opf.Package) {
		p.SetTitle(&newTitle, nil)
	})
	if err != nil {
		t.Fatal(err)
	}

	if out == nil {
		t.Fatal("expected bytes after title change")
	}
	// Re-parse and verify.
	o2, _ := opf.Parse(out)
	m := o2.Metadata("")

	if m.Title != "New" {
		t.Errorf("title = %q", m.Title)
	}
}

func TestApplyDedup(t *testing.T) {
	// Apply with no actual changes returns nil.
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf">
  <metadata>
    <dc:title xmlns:dc="http://purl.org/dc/elements/1.1/">Same</dc:title>
  </metadata>
</package>`
	o, _ := opf.Parse([]byte(doc))

	out, err := o.Apply(func(p *opf.Package) {
		p.SetTitle(nil, nil) // nil = no change
	})
	if err != nil {
		t.Fatal(err)
	}

	if out != nil {
		t.Error("no-op should return nil")
	}
}
