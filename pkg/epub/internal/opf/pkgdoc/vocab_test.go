package pkgdoc

import (
	"strings"
	"testing"
)

func TestExpand(t *testing.T) {
	bindings := map[string]string{
		"media":  "http://www.idpf.org/epub/vocab/overlays/#",
		"dc":     "http://purl.org/dc/elements/1.1/",
		"custom": "http://example.com/",
	}

	targets := []struct {
		in   string
		bind map[string]string
		want string
	}{
		{"media:active-class", bindings, "http://www.idpf.org/epub/vocab/overlays/#active-class"},
		{"media:active-class", map[string]string{}, "media:active-class"},
		{"plainname", bindings, "plainname"},
		{"custom:", bindings, "http://example.com/"},
		{"dc:title", bindings, "http://purl.org/dc/elements/1.1/title"},
		{"unknown:thing", bindings, "unknown:thing"},
	}

	for _, tc := range targets {
		got := expand(tc.in, tc.bind)
		if got != tc.want {
			t.Errorf("expand(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRefine(t *testing.T) {
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf"
         prefix="belongs-to-collection: http://purl.org/dc/terms/isPartOf">
  <metadata>
    <dc:identifier xmlns:dc="http://purl.org/dc/elements/1.1/" id="uid">urn:uuid:1</dc:identifier>
    <dc:title xmlns:dc="http://purl.org/dc/elements/1.1/">Book</dc:title>
    <meta refines="#uid" property="belongs-to-collection">Series</meta>
  </metadata>
</package>`

	d, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}

	// Find the title slot and create a Refine.
	el := d.DC("title")
	r := el.Refine("belongs-to-collection")

	// Title slot has no id, so refine won't find it.
	if r.Exists() {
		t.Error("title has no id, refine should not exist")
	}

	// The identifier slot does have an id.
	idEl := d.DC("identifier")
	r = idEl.Refine("belongs-to-collection")

	if !r.Exists() {
		t.Error("identifier's refine should exist")
	}

	if got := r.Get(); got != "Series" {
		t.Errorf("Get = %q", got)
	}
}

func TestEnsureIDMinting(t *testing.T) {
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf">
  <metadata>
    <dc:identifier xmlns:dc="http://purl.org/dc/elements/1.1/">urn:uuid:test</dc:identifier>
    <dc:creator xmlns:dc="http://purl.org/dc/elements/1.1/">Author</dc:creator>
    <dc:creator xmlns:dc="http://purl.org/dc/elements/1.1/">Author2</dc:creator>
  </metadata>
</package>`

	d, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}

	// Both creators have no ID yet.
	c1 := d.DC("creator")
	c2 := d.DCAll("creator")[1]

	id1 := c1.mintID()
	if id1 == "" {
		t.Fatal("mintID returned empty")
	}

	id2 := c2.mintID()
	if id2 == "" {
		t.Fatal("mintID returned empty")
	}

	if id1 == id2 {
		t.Error("two elements should get different IDs")
	}
}

func TestPutEmptyClears(t *testing.T) {
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf">
  <metadata>
    <dc:identifier xmlns:dc="http://purl.org/dc/elements/1.1/" id="x">old</dc:identifier>
    <meta refines="#x" property="role">aut</meta>
  </metadata>
</package>`
	d, _ := Parse([]byte(doc))
	el := d.DC("identifier")
	r := el.Refine("role")

	if !r.Exists() {
		t.Fatal("precondition: refine should exist")
	}

	Put(r, "")

	if r.Exists() {
		t.Error("Put empty should clear")
	}
}

func TestNsPrefixRebind(t *testing.T) {
	// A document using a non-standard prefix for the OPF namespace.
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf"
         xmlns:xopf="http://www.idpf.org/2007/opf">
  <metadata>
    <dc:title xmlns:dc="http://purl.org/dc/elements/1.1/">T</dc:title>
  </metadata>
</package>`

	d, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}

	if got := d.ns.opf(); got != "xopf" {
		t.Errorf("opf() = %q, want xopf", got)
	}
}

func TestRefineSetValues(t *testing.T) {
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf"
         prefix="media: http://www.idpf.org/epub/vocab/overlays/#">
  <metadata>
    <dc:identifier xmlns:dc="http://purl.org/dc/elements/1.1/" id="uid">x</dc:identifier>
  </metadata>
</package>`
	d, _ := Parse([]byte(doc))
	el := d.DC("identifier")
	r := el.Refine("media:active-class")
	r.SetValues([]string{"a", "b", "c"}, "")
	vals := r.Values()
	if len(vals) != 3 {
		t.Errorf("expected 3 values, got %v", vals)
	}
}

func TestRefineSchemed(t *testing.T) {
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf">
  <metadata>
    <dc:identifier xmlns:dc="http://purl.org/dc/elements/1.1/" id="uid">x</dc:identifier>
    <meta refines="#uid" property="belongs-to-collection" scheme="dcterms:collection-type">series</meta>
    <meta refines="#uid" property="belongs-to-collection">Other</meta>
  </metadata>
</package>`
	d, _ := Parse([]byte(doc))
	el := d.DC("identifier")

	// Unschemed only.
	r := el.Refine("belongs-to-collection").Unschemed()
	if got := r.Get(); got != "Other" {
		t.Errorf("Unschemed Get = %q", got)
	}

	// Schemed.
	r2 := el.Refine("belongs-to-collection").Schemed("dcterms:collection-type")
	if got := r2.Get(); got != "series" {
		t.Errorf("Schemed Get = %q", got)
	}
}

func TestPutClearsSlot(t *testing.T) {
	doc := `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf">
  <metadata>
    <dc:title xmlns:dc="http://purl.org/dc/elements/1.1/">T</dc:title>
    <dc:rights xmlns:dc="http://purl.org/dc/elements/1.1/">MIT</dc:rights>
  </metadata>
</package>`
	d, _ := Parse([]byte(doc))
	// DC("rights") is a Slot-like with Clear() via Element.
	el := d.DC("rights")
	if !el.Exists() {
		t.Fatal("precondition")
	}

	el.Remove()

	if el.Exists() {
		t.Error("after Remove, should not exist")
	}
}

func pkgWithPrefix(t *testing.T, prefix string) *Doc {
	t.Helper()

	attr := ""
	if prefix != "" {
		attr = ` prefix="` + prefix + `"`
	}

	doc, err := Parse([]byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="pub-id"` + attr + `>
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="pub-id">urn:uuid:1234</dc:identifier>
  </metadata>
</package>`))
	if err != nil {
		t.Fatal(err)
	}

	return doc
}

// D.1.4: a whitespace-separated list of "prefix: URL" pairs, which real files
// wrap.
func TestBindingsParsesThePrefixAttribute(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
		want         map[string]string
	}{
		{"single pair", "dct: http://purl.org/dc/terms/", map[string]string{"dct": "http://purl.org/dc/terms/"}},
		{"several pairs", "a: http://a/ b: http://b/", map[string]string{"a": "http://a/", "b": "http://b/"}},
		{"wrapped across lines", "a:\n      http://a/\n      b: http://b/", map[string]string{"a": "http://a/", "b": "http://b/"}},
		{"trailing prefix with no URL binds nothing", "a: http://a/ b:", map[string]string{"a": "http://a/", "b": ""}},
		{"entry missing its colon is skipped", "a http://a/", map[string]string{"a": ""}},
		{"absent attribute leaves the reserved set", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := pkgWithPrefix(t, tc.prefix).vocab.bindings()

			for name, url := range reservedPrefixes {
				if _, declared := tc.want[name]; declared {
					continue
				}

				if got[name] != url {
					t.Errorf("reserved %q = %q, want %q", name, got[name], url)
				}
			}

			for name, url := range tc.want {
				if url == "" {
					if _, bound := got[name]; bound {
						t.Errorf("%q was bound, want it ignored", name)
					}

					continue
				}

				if got[name] != url {
					t.Errorf("%q = %q, want %q", name, got[name], url)
				}
			}
		})
	}
}

func TestSpell(t *testing.T) {
	const dcterms = "http://purl.org/dc/terms/"
	for _, tc := range []struct {
		name, prefix, in, want string
		declares               string
	}{
		{
			name: "default vocabulary is unchanged",
			in:   "belongs-to-collection", want: "belongs-to-collection",
		},
		{
			name: "reserved prefix is unchanged when nothing rebinds it",
			in:   "dcterms:modified", want: "dcterms:modified",
		},
		{
			name:   "a declaration agreeing with the reserved binding is unchanged",
			prefix: "dcterms: " + dcterms,
			in:     "dcterms:modified", want: "dcterms:modified",
		},
		{
			name:   "reuses a prefix the document already binds to the vocabulary",
			prefix: "dcterms: http://example.com/# dct: " + dcterms,
			in:     "dcterms:modified", want: "dct:modified",
		},
		{
			name:   "lowest name wins when two prefixes are bound to it",
			prefix: "dcterms: http://example.com/# zz: " + dcterms + " aa: " + dcterms,
			in:     "dcterms:modified", want: "aa:modified",
		},
		{
			name:   "declares one when the document rebound ours and offers no other",
			prefix: "dcterms: http://example.com/#",
			in:     "dcterms:modified", want: "dcterms2:modified",
			declares: "dcterms2: " + dcterms,
		},
		{
			name:   "suffixes past a taken name",
			prefix: "dcterms: http://example.com/# dcterms2: http://example.org/#",
			in:     "dcterms:modified", want: "dcterms3:modified",
			declares: "dcterms3: " + dcterms,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := pkgWithPrefix(t, tc.prefix)
			if got := d.vocab.spell(tc.in); got != tc.want {
				t.Errorf("spell(%q) = %q, want %q", tc.in, got, tc.want)
			}

			declared := attr(d.pkg, "prefix")
			if tc.declares == "" {
				if declared != tc.prefix {
					t.Errorf("prefix attribute = %q, want it untouched at %q", declared, tc.prefix)
				}

				return
			}

			if !strings.Contains(declared, tc.declares) {
				t.Errorf("prefix attribute = %q, want it to declare %q", declared, tc.declares)
			}

			if tc.prefix != "" && !strings.HasPrefix(declared, tc.prefix) {
				t.Errorf("prefix attribute = %q, want the document's own declarations kept in front", declared)
			}
		})
	}
}
