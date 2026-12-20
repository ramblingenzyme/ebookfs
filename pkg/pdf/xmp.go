package pdf

import (
	"errors"
	"strconv"
	"strings"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
)

const (
	rdfNS = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	dcNS  = "http://purl.org/dc/elements/1.1/"
	xmpNS = "http://ns.adobe.com/xap/1.0/"
	pdfNS = "http://ns.adobe.com/pdf/1.3/"
	idqNS = "http://ns.adobe.com/xmp/Identifier/qual/1.0/"
	// ADR 0030 says why these are calibre's namespaces.
	calibreNS   = "http://calibre-ebook.com/xmp-namespace"
	calibreSINS = "http://calibre-ebook.com/xmp-namespace-series-index"
)

// prefixes are the prefixes a new property's namespace is declared with.
var prefixes = map[string]string{
	rdfNS: "rdf", dcNS: "dc", xmpNS: "xmp", pdfNS: "pdf", calibreNS: "calibre", calibreSINS: "calibreSI",
}

const emptyPacket = `<?xpacket begin="` + "\uFEFF" + `" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="` + rdfNS + `"><rdf:Description rdf:about=""/></rdf:RDF></x:xmpmeta>
<?xpacket end="w"?>`

// packet is a parsed XMP packet (§14.3.2, XMP Part 1 §7).
type packet struct {
	doc *etree.Document
	rdf *etree.Element
}

func parsePacket(data []byte) (*packet, error) {
	doc, err := xmltree.Parse(data)
	if err != nil {
		return nil, err
	}

	rdf := rdfOf(doc)
	if rdf == nil {
		return nil, errors.New("packet has no rdf:RDF")
	}

	return &packet{doc: doc, rdf: rdf}, nil
}

// rdfOf finds rdf:RDF at the root or inside x:xmpmeta (XMP Part 1 §7.3).
func rdfOf(doc *etree.Document) *etree.Element {
	root := doc.Root()
	for _, e := range append([]*etree.Element{root}, root.ChildElements()...) {
		if xmltree.Is(e, rdfNS, "RDF") {
			return e
		}
	}

	return nil
}

func (p *packet) descriptions() []*etree.Element {
	return xmltree.Children(p.rdf, rdfNS, "Description")
}

// find returns a property's first element form or, failing that, its value
// in attribute form (XMP Part 1 §7.9.2.2).
func (p *packet) find(ns, local string) (*etree.Element, string) {
	for _, d := range p.descriptions() {
		if e := xmltree.Child(d, ns, local); e != nil {
			return e, ""
		}
	}

	for _, d := range p.descriptions() {
		if a := xmltree.FindAttr(d, ns, local); a != nil {
			return nil, nonBlank(a.Value)
		}
	}

	return nil, ""
}

// single reads a single-valued field. Of a language alternative it takes
// x-default (XMP Part 1 §8.2.2), of an array its first item, skipping blank
// items in either.
func (p *packet) single(ns, local string) string {
	e, v := p.find(ns, local)
	if e == nil {
		return v
	}

	items := items(e)
	if items == nil {
		return value(e)
	}

	for _, li := range items {
		if li.SelectAttrValue("xml:lang", "") == "x-default" && value(li) != "" {
			return value(li)
		}
	}

	if vs := values(items); len(vs) > 0 {
		return vs[0]
	}

	return ""
}

func (p *packet) list(ns, local string) []string {
	e, v := p.find(ns, local)

	switch {
	case e == nil && v == "":
		return nil
	case e == nil:
		return []string{v}
	}

	if items := items(e); items != nil {
		return values(items)
	}

	if v := value(e); v != "" {
		return []string{v}
	}

	return nil
}

func (p *packet) series() *Series {
	e, name := p.find(calibreNS, "series")
	if e == nil {
		if name == "" {
			return nil
		}

		return &Series{Name: name}
	}

	s := Series{Name: value(e)}
	if r := resource(e); r != nil {
		s = Series{Name: structField(r, rdfNS, "value"), Index: structField(r, calibreSINS, "series_index")}
	}

	if s.Name == "" {
		return nil
	}

	return &s
}

// identifiers adds xmp:Identifier items, whose scheme is an xmpidq:Scheme
// qualifier, then dc:identifier, then PRISM's.
func (p *packet) identifiers(add func(value, fallback string, stated ...string)) {
	e, v := p.find(xmpNS, "Identifier")
	add(v, "")

	if e != nil {
		for _, li := range items(e) {
			if r := resource(li); r != nil {
				add(structField(r, rdfNS, "value"), "", structField(r, idqNS, "Scheme"))
			} else {
				add(value(li), "")
			}
		}
	}

	for _, v := range p.list(dcNS, "identifier") {
		add(v, "")
	}

	add(p.prism("doi"), "doi")
	add(p.prism("isbn"), "isbn")
}

// prismNSs are the namespaces PRISM has used, newest first, since each
// version changed the URI and writers use them all.
var prismNSs = []string{
	"http://prismstandard.org/namespaces/basic/3.0/",
	"http://prismstandard.org/namespaces/basic/2.1/",
	"http://prismstandard.org/namespaces/basic/2.0/",
	"http://prismstandard.org/namespaces/basic/1.2/",
}

// prism reads the PRISM property in the newest namespace that holds it.
func (p *packet) prism(local string) string {
	for _, ns := range prismNSs {
		if v := p.single(ns, local); v != "" {
			return v
		}
	}

	return ""
}

// items returns the rdf:li of e's Alt, Bag or Seq, or nil if it has none.
func items(e *etree.Element) []*etree.Element {
	for _, kind := range []string{"Alt", "Bag", "Seq"} {
		if c := xmltree.Child(e, rdfNS, kind); c != nil {
			return xmltree.Children(c, rdfNS, "li")
		}
	}

	return nil
}

func values(items []*etree.Element) []string {
	var vs []string

	for _, li := range items {
		if v := value(li); v != "" {
			vs = append(vs, v)
		}
	}

	return vs
}

// value reads a simple value: a URI (XMP Part 1 §7.5), a structure's
// rdf:value, or text.
func value(e *etree.Element) string {
	if a := xmltree.FindAttr(e, rdfNS, "resource"); a != nil {
		return nonBlank(a.Value)
	}

	if r := resource(e); r != nil {
		return structField(r, rdfNS, "value")
	}

	return nonBlank(e.Text())
}

// resource returns the element holding e's structure fields, whether
// written with rdf:parseType="Resource" or as a nested rdf:Description.
func resource(e *etree.Element) *etree.Element {
	if xmltree.Attr(e, rdfNS, "parseType") == "Resource" {
		return e
	}

	return xmltree.Child(e, rdfNS, "Description")
}

// structField reads a structure field in attribute or element form.
func structField(r *etree.Element, ns, local string) string {
	if a := xmltree.FindAttr(r, ns, local); a != nil {
		return nonBlank(a.Value)
	}

	if c := xmltree.Child(r, ns, local); c != nil {
		return nonBlank(c.Text())
	}

	return ""
}

func nonBlank(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}

	return s
}

// replace removes every form of a property from every rdf:Description, then
// writes vs, if any, in the given form: "Alt", "Bag", "Seq", or "" for a
// simple value.
func (p *packet) replace(ns, local, form string, vs ...string) {
	for _, d := range p.descriptions() {
		xmltree.DelAttr(d, ns, local)

		for _, c := range xmltree.Children(d, ns, local) {
			d.RemoveChild(c)
		}
	}

	if len(vs) == 0 {
		return
	}

	e := p.add(ns, local)
	if form == "" {
		e.SetText(vs[0])
		return
	}

	rdf := prefix(e, rdfNS)
	list := e.CreateElement(rdf + ":" + form)

	for _, v := range vs {
		li := list.CreateElement(rdf + ":li")
		if form == "Alt" {
			li.CreateAttr("xml:lang", "x-default")
		}

		li.SetText(v)
	}
}

// replaceSeries writes s as calibre does (ADR 0030).
func (p *packet) replaceSeries(s *Series) {
	p.replace(calibreNS, "series", "")

	if s == nil {
		return
	}

	e := p.add(calibreNS, "series")
	rdf, si := prefix(e, rdfNS), prefix(e.Parent(), calibreSINS)
	e.CreateAttr(rdf+":parseType", "Resource")
	e.CreateElement(rdf + ":value").SetText(s.Name)

	if s.Index != "" {
		e.CreateElement(si + ":series_index").SetText(s.Index)
	}
}

// add appends an empty property to the first rdf:Description, adding one if
// the packet has none.
func (p *packet) add(ns, local string) *etree.Element {
	ds := p.descriptions()
	if len(ds) == 0 {
		d := p.rdf.CreateElement(prefix(p.rdf, rdfNS) + ":Description")
		d.CreateAttr(prefix(d, rdfNS)+":about", "")
		ds = append(ds, d)
	}

	e := ds[0].CreateElement(prefix(ds[0], ns) + ":" + local)
	ds[0].CreateText("\n")

	return e
}

// prefix returns a prefix bound to ns in scope at e, declaring one on e if
// none is. A preferred prefix already bound elsewhere gains a number.
func prefix(e *etree.Element, ns string) string {
	for a := e; a != nil; a = a.Parent() {
		for _, attr := range a.Attr {
			if attr.Space == "xmlns" && attr.Value == ns {
				return attr.Key
			}
		}
	}

	want := prefixes[ns]

	p := want
	for n := 2; bound(e, p); n++ {
		p = want + strconv.Itoa(n)
	}

	e.CreateAttr("xmlns:"+p, ns)

	return p
}

func bound(e *etree.Element, prefix string) bool {
	for a := e; a != nil; a = a.Parent() {
		if a.SelectAttr("xmlns:"+prefix) != nil {
			return true
		}
	}

	return false
}
