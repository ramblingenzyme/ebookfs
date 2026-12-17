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

func parse(t *testing.T, attrs, metadata string) *Doc {
	t.Helper()

	d, err := Parse([]byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="pub-id"` + attrs + `>
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">` + metadata + `</metadata>
</package>`))
	if err != nil {
		t.Fatal(err)
	}

	return d
}

func pkgWithPrefix(t *testing.T, prefix string) *Doc {
	t.Helper()

	attr := ""
	if prefix != "" {
		attr = ` prefix="` + prefix + `"`
	}

	return parse(t, attr, `<dc:identifier id="pub-id">urn:uuid:1234</dc:identifier>`)
}

func TestRefine(t *testing.T) {
	d := parse(t, ` prefix="belongs-to-collection: http://purl.org/dc/terms/isPartOf media: http://www.idpf.org/epub/vocab/overlays/#"`,
		`<dc:identifier id="uid">urn:uuid:1</dc:identifier><dc:title>Book</dc:title>
<meta refines="#uid" property="belongs-to-collection" scheme="dcterms:collection-type">series</meta>
<meta refines="#uid" property="belongs-to-collection">Series</meta>`)

	if d.DC("title").Refine("belongs-to-collection").Exists() {
		t.Error("an element without an id has a refinement")
	}

	r := d.DC("identifier").Refine("belongs-to-collection")
	if got := r.Unschemed().Get(); got != "Series" {
		t.Errorf("Unschemed Get = %q", got)
	}

	if s := r.Schemed("dcterms:collection-type"); !s.Exists() || s.Get() != "series" {
		t.Errorf("Schemed Exists = %v, Get = %q", s.Exists(), s.Get())
	}

	r = d.DC("identifier").Refine("media:active-class")
	r.SetValues([]string{"a", "b", "c"}, "")

	if got := r.Values(); len(got) != 3 {
		t.Errorf("Values after SetValues = %v", got)
	}

	Put(r, "")

	if r.Exists() {
		t.Error("Put of an empty value left the refinement")
	}
}

func TestMintIDGivesEachElementItsOwn(t *testing.T) {
	d := parse(t, "", `<dc:creator>Author</dc:creator><dc:creator>Author2</dc:creator>`)

	creators := d.DCAll("creator")
	if id1, id2 := creators[0].mintID(), creators[1].mintID(); id1 == "" || id1 == id2 {
		t.Errorf("minted %q and %q", id1, id2)
	}
}

func TestRemove(t *testing.T) {
	el := parse(t, "", `<dc:title>T</dc:title><dc:rights>MIT</dc:rights>`).DC("rights")
	el.Remove()

	if el.Exists() {
		t.Error("element exists after Remove")
	}
}

func TestOPFPrefixRebound(t *testing.T) {
	if got := parse(t, ` xmlns:xopf="http://www.idpf.org/2007/opf"`, `<dc:title>T</dc:title>`).ns.opf(); got != "xopf" {
		t.Errorf("opf() = %q, want xopf", got)
	}
}
