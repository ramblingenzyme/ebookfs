package xmp_test

import (
	"encoding/xml"
	"slices"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/pdf/internal/xmp"
)

var (
	title   = xml.Name{Space: xmp.NSDC, Local: "title"}
	creator = xml.Name{Space: xmp.NSDC, Local: "creator"}
	series  = xml.Name{Space: xmp.NSCalibre, Local: "series"}
)

// packet binds dc to the prefix d, so nothing passes by matching "dc:".
func packet(descriptions string) string {
	return `<?xpacket begin="` + "\uFEFF" + `" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
<r:RDF xmlns:r="` + xmp.NSRDF + `" xmlns:d="` + xmp.NSDC + `" xmlns:u="urn:unknown">
` + descriptions + `
</r:RDF>
</x:xmpmeta>
   ` + `
<?xpacket end="w"?>`
}

func parse(t *testing.T, data string) *xmp.Packet {
	t.Helper()

	p, err := xmp.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}

	return p
}

func values(t *testing.T, p *xmp.Packet, name xml.Name) []string {
	t.Helper()

	v, _ := p.Values(name)

	return v
}

func TestEditKeepsWhatItDoesNotTouch(t *testing.T) {
	kept := []string{
		`<?xpacket begin="` + "\uFEFF" + `" id="W5M0MpCehiHzreSzNTczkc9d"?>`,
		`<!-- a comment -->`,
		`<u:thing u:q="1"><u:part>a &amp; b</u:part></u:thing>`,
		`<u:cdata><![CDATA[x < y]]></u:cdata>`,
		// A literal newline here would read back as a space (XML 1.0 §3.3.3).
		`u:lines="one&#xA;two"`,
		`<r:li xml:lang="fr">Droits</r:li>`,
		"</x:xmpmeta>\n   \n" + `<?xpacket end="w"?>`,
	}
	data := packet(`<r:Description r:about="" ` + kept[4] + `>` + kept[1] + kept[2] + kept[3] + `
<d:title>Old</d:title>
<d:rights><r:Alt><r:li xml:lang="x-default">Rights</r:li>` + kept[5] + `</r:Alt></d:rights>
</r:Description>`)

	out := string(parse(t, data).Edit([]xmp.Property{{Name: title, Form: xmp.Alt, Values: []string{"New"}}}))
	for _, want := range kept {
		if !strings.Contains(out, want) {
			t.Errorf("lost %q from\n%s", want, out)
		}
	}
}

func TestEditReplacesEveryCopy(t *testing.T) {
	data := packet(`<r:Description r:about="urn:doc" d:title="Attribute" d:creator="Kept"/>
<r:Description r:about="urn:doc"><d:title>Element</d:title></r:Description>`)

	out := parse(t, data).Edit([]xmp.Property{{Name: title, Form: xmp.Alt, Values: []string{"New"}}})
	if strings.Contains(string(out), "Attribute") || strings.Contains(string(out), "Element") {
		t.Errorf("an old title survived in\n%s", out)
	}

	// §7.4: every rdf:Description has the same rdf:about.
	if n := strings.Count(string(out), `about="urn:doc"`); n != 3 {
		t.Errorf("%d descriptions about urn:doc, want 3, in\n%s", n, out)
	}

	p := parse(t, string(out))
	if got := values(t, p, title); !slices.Equal(got, []string{"New"}) {
		t.Errorf("title = %q", got)
	}

	if got := values(t, p, creator); !slices.Equal(got, []string{"Kept"}) {
		t.Errorf("creator = %q", got)
	}
}

func TestEditRemovesAPropertyWithoutValues(t *testing.T) {
	out := parse(t, packet(`<r:Description><d:title>Old</d:title></r:Description>`)).Edit([]xmp.Property{{Name: title}})
	if _, ok := parse(t, string(out)).Values(title); ok {
		t.Errorf("title survived in\n%s", out)
	}
}

// Save keeps the packet it read if a later step fails.
func TestEditLeavesThePacketAlone(t *testing.T) {
	p := parse(t, packet(`<r:Description d:creator="A"><d:title>Old</d:title></r:Description>`))
	p.Edit([]xmp.Property{{Name: title}, {Name: creator}})

	if got := slices.Concat(values(t, p, title), values(t, p, creator)); !slices.Equal(got, []string{"Old", "A"}) {
		t.Errorf("after Edit, the packet holds %q", got)
	}
}

func TestEditRoundTripsEachForm(t *testing.T) {
	const awkward = "a \"b\" <c> & 'd'\r\n\te"

	index := xml.Name{Space: xmp.NSCalibreSI, Local: "series_index"}

	for name, p := range map[string]*xmp.Packet{
		"new packet":       nil,
		"self-closing RDF": parse(t, `<r:RDF xmlns:r="`+xmp.NSRDF+`"/>`),
		"byte order mark":  parse(t, "\uFEFF"+`<?xml version="1.0"?>`+packet("")),
	} {
		t.Run(name, func(t *testing.T) {
			got := parse(t, string(p.Edit([]xmp.Property{
				{Name: title, Form: xmp.Alt, Values: []string{awkward}},
				{Name: creator, Form: xmp.Seq, Values: []string{"B", "A"}},
				{Name: series, Values: []string{awkward}, Qualifiers: map[xml.Name]string{index: "2"}},
			})))

			if v := values(t, got, title); !slices.Equal(v, []string{awkward}) {
				t.Errorf("title = %q", v)
			}

			if v := values(t, got, creator); !slices.Equal(v, []string{"B", "A"}) {
				t.Errorf("creator = %q", v)
			}

			items, _ := got.Items(series)
			if len(items) != 1 || items[0].Value != awkward || items[0].Qualifiers[index] != "2" {
				t.Errorf("series = %+v", items)
			}
		})
	}
}
