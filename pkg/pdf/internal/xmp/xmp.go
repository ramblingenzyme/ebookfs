// Package xmp reads and edits the properties of an XMP packet (Adobe XMP
// Specification Part 1).
//
// Edit keeps everything it does not touch: unknown namespaces, qualifiers,
// comments and the packet wrapper. A property is replaced whole, wherever it
// was, by a copy in one new rdf:Description, which §7.4 allows alongside the
// others.
package xmp

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/beevik/etree"
)

const (
	NSRDF = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	NSDC  = "http://purl.org/dc/elements/1.1/"
	NSXMP = "http://ns.adobe.com/xap/1.0/"
	NSPDF = "http://ns.adobe.com/pdf/1.3/"
	// NSXMPIdq qualifies an xmp:Identifier with its scheme (XMP Part 2).
	NSXMPIdq = "http://ns.adobe.com/xmp/Identifier/qual/1.0/"
	// NSCalibre and NSCalibreSI are calibre's own, which it writes into every
	// PDF it edits: series, sort title and author sort.
	NSCalibre   = "http://calibre-ebook.com/xmp-namespace"
	NSCalibreSI = "http://calibre-ebook.com/xmp-namespace-series-index"
)

// NSPRISM lists the PRISM Basic namespaces, one per version, that
// publishers write a DOI, ISBN or publication date under.
var NSPRISM = []string{
	"http://prismstandard.org/namespaces/basic/3.0/",
	"http://prismstandard.org/namespaces/basic/2.1/",
	"http://prismstandard.org/namespaces/basic/2.0/",
	"http://prismstandard.org/namespaces/basic/1.2/",
}

var prefixes = map[string]string{
	NSRDF: "rdf", NSDC: "dc", NSXMP: "xmp", NSPDF: "pdf",
	NSXMPIdq: "xmpidq", NSCalibre: "calibre", NSCalibreSI: "calibreSI",
}

// maxTags bounds the memory a packet's tree takes, since the deflated form of
// one can be a thousandth of its size. It counts start and end tags.
const maxTags = 1 << 19

// Packet is a parsed XMP packet.
type Packet struct {
	doc *etree.Document
	rdf *etree.Element
}

// Parse requires well-formed XML holding an rdf:RDF element.
func Parse(data []byte) (*Packet, error) {
	if bytes.Count(data, []byte("<")) > maxTags {
		return nil, fmt.Errorf("xmp: more than %d tags", maxTags)
	}

	doc := etree.NewDocument()
	doc.ReadSettings.PreserveCData = true
	// The canonical forms escape line breaks that a reader would otherwise
	// normalize away (XML 1.0 §2.11, §3.3.3).
	doc.WriteSettings.CanonicalText = true
	doc.WriteSettings.CanonicalAttrVal = true

	if err := doc.ReadFromBytes(data); err != nil {
		return nil, fmt.Errorf("xmp: %w", err)
	}

	return newPacket(doc)
}

func newPacket(doc *etree.Document) (*Packet, error) {
	for _, e := range doc.FindElements("//RDF") {
		if is(e, rdf("RDF")) {
			return &Packet{doc: doc, rdf: e}, nil
		}
	}

	return nil, errors.New("xmp: no rdf:RDF element")
}

// Form is how a property's value is written (§6.3, §8.2.2).
type Form int

const (
	Simple Form = iota
	Alt         // a language alternative; the value is written as x-default
	Bag
	Seq
)

// Property is a value for Edit. Empty Values removes the property.
// Qualifiers apply to a Simple value (§6.4). A non-nil map, even an empty one,
// writes the value in the rdf:parseType="Resource" form, with the value in
// rdf:value, which readers of a qualified property look for.
type Property struct {
	Name       xml.Name
	Form       Form
	Values     []string
	Qualifiers map[xml.Name]string
}

// Item is one value of a property, with its qualifiers: a simple value's, or
// one array item's (§6.4, §7.8).
type Item struct {
	Value      string
	Qualifiers map[xml.Name]string
}

// Items returns a property's items, and false if no rdf:Description holds it
// or p is nil. An array yields its items in order, except that a language
// alternative's x-default comes first. A simple value yields one item.
func (p *Packet) Items(name xml.Name) ([]Item, bool) {
	if p == nil {
		return nil, false
	}

	for _, d := range p.descriptions() {
		if v, ok := attr(d, name); ok {
			return []Item{{Value: v}}, true
		}

		if prop := child(d, name); prop != nil {
			return items(prop), true
		}
	}

	return nil, false
}

// Values is Items without the qualifiers.
func (p *Packet) Values(name xml.Name) ([]string, bool) {
	items, ok := p.Items(name)

	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Value
	}

	return out, ok
}

// Edit returns the packet with each property in props replaced. Every
// existing copy is removed, and the new values are written in one new
// rdf:Description at the end of rdf:RDF. A nil Packet edits an empty one, so
// Edit also creates packets.
func (p *Packet) Edit(props []Property) []byte {
	out := p.clone()

	for _, d := range out.descriptions() {
		removeProperties(d, props)
	}

	if slices.ContainsFunc(props, func(p Property) bool { return len(p.Values) > 0 }) {
		out.describe(props)
	}

	data, _ := out.doc.WriteToBytes() // fails only if its buffer does

	return data
}

func (p *Packet) clone() *Packet {
	var (
		out *Packet
		err error
	)

	if p == nil {
		out, err = Parse([]byte(skeleton))
	} else {
		out, err = newPacket(p.doc.Copy())
	}

	if err != nil {
		panic(fmt.Sprintf("xmp: a packet that parsed no longer does: %v", err))
	}

	return out
}

const skeleton = "<?xpacket begin=\"\uFEFF\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>\n" +
	"<x:xmpmeta xmlns:x=\"adobe:ns:meta/\">\n" +
	"<rdf:RDF xmlns:rdf=\"" + NSRDF + "\">\n" +
	"</rdf:RDF>\n" +
	"</x:xmpmeta>\n" +
	"<?xpacket end=\"w\"?>"

func (p *Packet) descriptions() []*etree.Element { return children(p.rdf, rdf("Description")) }

// describe adds an rdf:Description of the properties that have values. Its
// rdf:about matches the existing descriptions', as §7.4 requires.
func (p *Packet) describe(props []Property) {
	about := ""
	if ds := p.descriptions(); len(ds) > 0 {
		about, _ = attr(ds[0], rdf("about"))
	}

	d := p.rdf.CreateElement("rdf:Description")
	d.CreateAttr("rdf:about", about)

	// Declaring every prefix here means none can clash with the packet's own.
	for _, ns := range slices.Sorted(maps.Keys(prefixes)) {
		d.CreateAttr("xmlns:"+prefixes[ns], ns)
	}

	for _, prop := range props {
		if len(prop.Values) > 0 {
			d.CreateText("\n")
			writeProperty(d, prop)
		}
	}

	d.CreateText("\n")
	p.rdf.CreateText("\n")
}
