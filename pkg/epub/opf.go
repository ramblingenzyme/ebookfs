package epub

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
)

const (
	opfNS  = "http://www.idpf.org/2007/opf"
	dcNS   = "http://purl.org/dc/elements/1.1/"
	dc10NS = "http://purl.org/dc/elements/1.0/"

	// D.1.3: an unprefixed property names a term in this vocabulary.
	metaVocab   = "http://idpf.org/epub/vocab/package/meta/#"
	dctermsVoc  = "http://purl.org/dc/terms/"
	marcVoc     = "http://id.loc.gov/vocabulary/"
	onixVoc     = "http://www.editeur.org/ONIX/book/codelists/current.html#"
	relators    = marcVoc + "relators"
	onixIDTypes = onixVoc + "codelist5"
)

// calibre's metas, the only place EPUB 2 has for a series or sort title.
const (
	calibreSeries      = "calibre:series"
	calibreSeriesIndex = "calibre:series_index"
	calibreTitleSort   = "calibre:title_sort"
)

// reserved holds D.1.5's reserved prefixes, which need no declaration.
var reserved = map[string]string{
	"a11y":      "http://www.idpf.org/epub/vocab/package/a11y/#",
	"dcterms":   dctermsVoc,
	"marc":      marcVoc,
	"media":     "http://www.idpf.org/epub/vocab/overlays/#",
	"onix":      onixVoc,
	"rendition": "http://www.idpf.org/vocab/rendition/#",
	"schema":    "http://schema.org/",
	"xsd":       "http://www.w3.org/2001/XMLSchema#",
}

// pkgDoc is a parsed package document, with the lookups reading and writing
// share and the edits writing makes.
type pkgDoc struct {
	doc   *etree.Document
	root  *etree.Element
	vocab map[string]string
	// refs maps an id to the metas refining it. Removing an element leaves
	// its entry behind, so readers skip detached elements.
	refs map[string][]*etree.Element
	// ids holds every id the document had when parsed, plus each one minted
	// since. A removed element's id stays taken, so a mint does not depend
	// on the order an edit removes and adds elements in.
	ids map[string]bool
}

func parsePackage(data []byte) (*pkgDoc, error) {
	doc, err := xmltree.Parse(data)
	if err != nil {
		return nil, err
	}

	p := &pkgDoc{doc: doc, root: doc.Root(), refs: map[string][]*etree.Element{}, ids: map[string]bool{}}
	p.vocab = bindings(xmltree.Attr(p.root, "", "prefix"))

	for _, e := range doc.FindElements("//*") {
		if id := elementID(e); id != "" {
			p.ids[id] = true
		}
	}

	for _, m := range p.metas() {
		if id := refinedID(m); id != "" {
			p.refs[id] = append(p.refs[id], m)
		}
	}

	return p, nil
}

// bindings reads D.1.4's prefix attribute: "name: URL" pairs separated by
// whitespace. A malformed pair binds nothing, and the reserved prefixes stay
// bound unless the document rebinds them.
func bindings(attr string) map[string]string {
	vocab := maps.Clone(reserved)
	tokens := strings.Fields(attr)

	for i := 0; i < len(tokens); i++ {
		name, ok := strings.CutSuffix(tokens[i], ":")
		if !ok || name == "" || i+1 == len(tokens) || strings.HasSuffix(tokens[i+1], ":") {
			continue
		}

		vocab[name] = tokens[i+1]
		i++
	}

	return vocab
}

func (p *pkgDoc) epub3() bool {
	major, _, _ := strings.Cut(collapse(xmltree.Attr(p.root, "", "version")), ".")
	n, err := strconv.Atoi(major)

	return err == nil && n >= 3
}

// ns is the package document's own namespace: the OPF namespace, or none in
// an OEBPS 1 document.
func (p *pkgDoc) ns() string { return p.root.NamespaceURI() }

func (p *pkgDoc) child(local string) *etree.Element { return xmltree.Child(p.root, p.ns(), local) }

func (p *pkgDoc) metadata() *etree.Element { return p.child("metadata") }

// metadataElements returns every metadata element in document order,
// looking inside OPF 2.0 §2.2's dc-metadata and x-metadata wrappers.
func (p *pkgDoc) metadataElements() []*etree.Element {
	md := p.metadata()
	if md == nil {
		return nil
	}

	var out []*etree.Element

	for _, e := range md.ChildElements() {
		if xmltree.Is(e, p.ns(), "dc-metadata") || xmltree.Is(e, p.ns(), "x-metadata") {
			out = append(out, e.ChildElements()...)
		} else {
			out = append(out, e)
		}
	}

	return out
}

// dcs returns the Dublin Core elements with the local name, DC 1.1 or the
// 1.0 that OEBPS 1 documents use.
func (p *pkgDoc) dcs(local string) []*etree.Element {
	var out []*etree.Element

	for _, e := range p.metadataElements() {
		if e.Tag == local && isDC(e) {
			out = append(out, e)
		}
	}

	return out
}

func isDC(e *etree.Element) bool {
	ns := e.NamespaceURI()
	return ns == dcNS || ns == dc10NS
}

func (p *pkgDoc) metas() []*etree.Element {
	var out []*etree.Element

	for _, e := range p.metadataElements() {
		if xmltree.Is(e, p.ns(), "meta") {
			out = append(out, e)
		}
	}

	return out
}

func (p *pkgDoc) namedMetas(name string) []*etree.Element {
	var out []*etree.Element

	for _, m := range p.metas() {
		if collapse(xmltree.Attr(m, "", "name")) == name {
			out = append(out, m)
		}
	}

	return out
}

// resolve expands a property or scheme to its URL (D.1.5). An unbound prefix
// passes through, since it then is the name itself.
func (p *pkgDoc) resolve(s string) string {
	s = collapse(s)
	if s == "" {
		return ""
	}

	prefix, ref, ok := strings.Cut(s, ":")
	if !ok {
		return metaVocab + s
	}

	if base, bound := p.vocab[prefix]; bound {
		return base + ref
	}

	return s
}

func (p *pkgDoc) property(m *etree.Element) string { return p.resolve(xmltree.Attr(m, "", "property")) }

func (p *pkgDoc) scheme(m *etree.Element) string { return p.resolve(xmltree.Attr(m, "", "scheme")) }

// spell names base+ref with a prefix that resolves back to it in this
// document. Of several bound to base, the alphabetically lowest wins. If the
// document rebound the usual prefix, a new one is declared beside it.
func (p *pkgDoc) spell(base, ref string) string {
	var names []string

	for name, url := range p.vocab {
		if url == base {
			names = append(names, name)
		}
	}

	if len(names) > 0 {
		return slices.Min(names) + ":" + ref
	}

	usual := "ns"

	for name, url := range reserved {
		if url == base {
			usual = name
		}
	}

	name := usual
	for n := 2; p.vocab[name] != ""; n++ {
		name = usual + strconv.Itoa(n)
	}

	p.vocab[name] = base

	decl := name + ": " + base
	if old := strings.TrimSpace(xmltree.Attr(p.root, "", "prefix")); old != "" {
		decl = old + " " + decl
	}

	p.root.CreateAttr("prefix", decl)

	return name + ":" + ref
}

// refinements returns the metas refining el whose property expands to prop.
func (p *pkgDoc) refinements(el *etree.Element, prop string) []*etree.Element {
	id := elementID(el)
	if id == "" {
		return nil
	}

	var out []*etree.Element

	for _, m := range p.refs[id] {
		if m.Parent() != nil && p.property(m) == prop {
			out = append(out, m)
		}
	}

	return out
}

// refinement returns the text of el's first non-empty refinement with the
// property, skipping one under a scheme other than those given. An empty
// scheme in schemes accepts an unschemed refinement.
func (p *pkgDoc) refinement(el *etree.Element, prop string, schemes ...string) string {
	for _, m := range p.refinements(el, prop) {
		if len(schemes) > 0 && !slices.Contains(schemes, p.scheme(m)) {
			continue
		}

		if v := text(m); v != "" {
			return v
		}
	}

	return ""
}

func elementID(e *etree.Element) string { return strings.TrimSpace(xmltree.Attr(e, "", "id")) }

// refinedID returns the id a refines attribute points at. EPUB 3.3 §5.3.6
// makes it a URL, so only the fragment is matched, and a path before it such
// as content.opf#c1 still binds.
func refinedID(m *etree.Element) string {
	_, frag, ok := strings.Cut(xmltree.Attr(m, "", "refines"), "#")
	if !ok {
		return ""
	}

	return strings.TrimSpace(frag)
}

// mintID gives el an id no element of the document has had, of the form
// kind, kind-2, kind-3 and so on.
func (p *pkgDoc) mintID(el *etree.Element, kind string) string {
	if id := elementID(el); id != "" {
		return id
	}

	base := "ebookfs-" + kind
	id := base

	for n := 2; p.ids[id]; n++ {
		id = base + "-" + strconv.Itoa(n)
	}

	p.ids[id] = true
	el.CreateAttr("id", id)

	return id
}

// text returns an element's character data before its first child element,
// with comments skipped and whitespace collapsed (EPUB 3.3 §5.5.2).
func text(e *etree.Element) string {
	var b strings.Builder

	for _, t := range e.Child {
		switch t := t.(type) {
		case *etree.CharData:
			b.WriteString(t.Data)
		case *etree.Comment:
		default:
			return collapse(b.String())
		}
	}

	return collapse(b.String())
}

// collapse applies XML 1.0 §3.3.3: tab, newline and carriage return become
// spaces, runs of spaces become one, and the ends are trimmed.
func collapse(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}), " ")
}

// legacyAttr returns an OPF 2.0 attribute such as opf:role by local name, in
// whatever namespace the file put it, collapsed.
func legacyAttr(e *etree.Element, local string) string {
	if a := findLegacyAttr(e, local); a != nil {
		return collapse(a.Value)
	}

	return ""
}

func findLegacyAttr(e *etree.Element, local string) *etree.Attr {
	for i, a := range e.Attr {
		if a.Key == local && a.Space != "xmlns" {
			return &e.Attr[i]
		}
	}

	return nil
}

func (p *pkgDoc) manifestItems() []*etree.Element {
	if m := p.child("manifest"); m != nil {
		return xmltree.Children(m, p.ns(), "item")
	}

	return nil
}

func mediaType(item *etree.Element) string {
	return strings.ToLower(collapse(xmltree.Attr(item, "", "media-type")))
}

// metadataElement returns <metadata>, creating it if the document has none.
func (p *pkgDoc) metadataElement() *etree.Element {
	if md := p.metadata(); md != nil {
		return md
	}

	md := etree.NewElement(p.tag("metadata"))
	insert(p.root, md, 0)

	return md
}

// tag spells a package-namespace element name with the root's own prefix.
func (p *pkgDoc) tag(local string) string {
	if p.root.Space != "" {
		return p.root.Space + ":" + local
	}

	return local
}

// dcParent returns where a new Dublin Core element goes: OPF 2.0 §2.2's
// dc-metadata if the document uses it.
func (p *pkgDoc) dcParent() *etree.Element {
	md := p.metadataElement()
	if w := xmltree.Child(md, p.ns(), "dc-metadata"); w != nil {
		return w
	}

	return md
}

// metaParent returns where a new meta goes: x-metadata if the document uses
// OPF 2.0 §2.2's wrappers, created beside dc-metadata if missing.
func (p *pkgDoc) metaParent() *etree.Element {
	md := p.metadataElement()
	if x := xmltree.Child(md, p.ns(), "x-metadata"); x != nil {
		return x
	}

	if xmltree.Child(md, p.ns(), "dc-metadata") == nil {
		return md
	}

	x := etree.NewElement(p.tag("x-metadata"))
	insert(md, x, len(md.Child))

	return x
}

func (p *pkgDoc) newDC(local, value string) *etree.Element {
	el := etree.NewElement(p.dcPrefix() + ":" + local)
	setText(el, value)

	return el
}

// dcPrefix reuses the prefix the document's Dublin Core elements already
// have, then any bound to DC, and declares dc only if neither exists.
func (p *pkgDoc) dcPrefix() string {
	for _, e := range p.metadataElements() {
		if isDC(e) && e.Space != "" {
			return e.Space
		}
	}

	if name := lookupPrefix(p.dcParent(), dcNS); name != "" {
		return name
	}

	return declare(p.metadataElement(), "dc", dcNS)
}

// opfPrefix finds or declares a prefix for the OPF namespace. An EPUB 2
// attribute needs one, since a default namespace does not apply to
// attributes (XML Namespaces §6.2).
func (p *pkgDoc) opfPrefix() string {
	if name := lookupPrefix(p.metadataElement(), opfNS); name != "" {
		return name
	}

	return declare(p.metadataElement(), "opf", opfNS)
}

func (p *pkgDoc) newMeta(attrs ...string) *etree.Element {
	m := etree.NewElement(p.tag("meta"))
	for i := 0; i+1 < len(attrs); i += 2 {
		m.CreateAttr(attrs[i], attrs[i+1])
	}

	return m
}

func (p *pkgDoc) appendMeta(m *etree.Element) {
	parent := p.metaParent()
	insert(parent, m, len(parent.Child))
}

// placeRun puts els, in order, into the places old's kept elements held, and
// drops each element of old that els leaves out. An element moves with the
// refinements directly after it, so the whitespace and comments between
// places stay where they were. Elements past the last place follow it, each
// on its own line. With no place left, els go after the last element with the
// local name, else at the end.
func (p *pkgDoc) placeRun(local string, old, els []*etree.Element) {
	for _, o := range old {
		if !slices.Contains(els, o) {
			p.drop(o)
		}
	}

	runs := make([][]etree.Token, len(els))
	for i, e := range els {
		runs[i] = p.run(e)
	}

	places := vacate(old, els, runs)
	if len(places) == 0 && len(els) > 0 {
		places = append(places, p.anchor(local))
	}

	fill(places, runs)
}

// vacate lifts the run of each element of old that els keeps, returning the
// places they held in document order. It removes the run of each element of
// els from outside old, so the element moves rather than repeats.
func vacate(old, els []*etree.Element, runs [][]etree.Token) []etree.Token {
	var places []etree.Token

	for _, o := range old {
		if i := slices.Index(els, o); i >= 0 {
			places = append(places, lift(runs[i]))
		}
	}

	for i, e := range els {
		if e.Parent() != nil && !slices.Contains(old, e) {
			removeRun(runs[i])
		}
	}

	return places
}

// fill puts each run into the next place, and each past the last place after
// the run before it.
func fill(places []etree.Token, runs [][]etree.Token) {
	for i, r := range runs {
		if i < len(places) {
			parent, at := places[i].Parent(), places[i].Index()
			parent.RemoveChildAt(at)
			insertTokens(parent, at, r)
		} else {
			insertAfter(runs[i-1][len(runs[i-1])-1], r...)
		}
	}
}

// run returns el and the refinements directly after it, with the whitespace
// between them.
func (p *pkgDoc) run(el *etree.Element) []etree.Token {
	out := []etree.Token{el}

	parent, id := el.Parent(), elementID(el)
	if parent == nil || id == "" {
		return out
	}

	for i := el.Index() + 1; i < len(parent.Child); {
		j := i
		if spaceAt(parent, j) {
			j++
		}

		if m, ok := child(parent, j).(*etree.Element); !ok || !slices.Contains(p.refs[id], m) {
			break
		}

		out = append(out, parent.Child[i:j+1]...)
		i = j + 1
	}

	return out
}

// anchor marks where a run with no element left goes.
func (p *pkgDoc) anchor(local string) etree.Token {
	mark := etree.NewText("")

	if same := p.dcs(local); len(same) > 0 {
		insertAfter(same[len(same)-1], mark)
	} else {
		parent := p.dcParent()
		insertTokens(parent, len(parent.Child), []etree.Token{mark, etree.NewText("\n")})
	}

	return mark
}

// drop removes el and every meta refining it.
func (p *pkgDoc) drop(el *etree.Element) {
	if id := elementID(el); id != "" {
		for _, m := range p.refs[id] {
			remove(m)
		}
	}

	remove(el)
}

// setRefinement gives el one refinement with the default-vocabulary property,
// holding value, or none if value is "". The first existing one is edited in
// place and the rest removed, for a property such as file-as that D.3
// allows once.
func (p *pkgDoc) setRefinement(el *etree.Element, kind, prop, value string) {
	if m := keepFirst(p.refinements(el, metaVocab+prop), value); m != nil {
		setText(m, value)
	} else if value != "" {
		p.addRefinement(el, kind, prop, "", value)
	}
}

// addRefinement adds a meta refining el, after el's other refinements when
// they share a parent, minting el an id if it has none.
func (p *pkgDoc) addRefinement(el *etree.Element, kind, prop, scheme, value string) {
	id := p.mintID(el, kind)

	m := p.newMeta("refines", "#"+id, "property", prop)
	if scheme != "" {
		m.CreateAttr("scheme", scheme)
	}

	m.SetText(value)

	parent := p.metaParent()
	if el.Parent() != parent {
		insert(parent, m, len(parent.Child))
	} else {
		last := el
		for _, r := range p.refs[id] {
			if r.Parent() == parent && r.Index() > last.Index() {
				last = r
			}
		}

		insertAfter(last, m)
	}

	p.refs[id] = append(p.refs[id], m)
}

// setLegacyAttr sets an OPF 2.0 attribute such as opf:file-as, found by local
// name, adding it under the OPF prefix if missing. "" removes it.
func (p *pkgDoc) setLegacyAttr(el *etree.Element, local, value string) {
	a := findLegacyAttr(el, local)

	switch {
	case value == "":
		for ; a != nil; a = findLegacyAttr(el, local) {
			el.RemoveAttr(a.FullKey())
		}
	case a != nil:
		a.Value = value
	default:
		el.CreateAttr(p.opfPrefix()+":"+local, value)
	}
}

// setCalibre gives the document one calibre meta with the name, holding
// value, or none if value is "".
func (p *pkgDoc) setCalibre(name, value string) {
	if m := keepFirst(p.namedMetas(name), value); m != nil {
		m.CreateAttr("content", value)
	} else if value != "" {
		p.appendMeta(p.newMeta("name", name, "content", value))
	}
}

// keepFirst removes every element of ms after the first, and the first too
// if value is "". It returns the one it kept, or nil.
func keepFirst(ms []*etree.Element, value string) *etree.Element {
	for i, m := range ms {
		if i > 0 || value == "" {
			remove(m)
		}
	}

	if len(ms) == 0 || value == "" {
		return nil
	}

	return ms[0]
}

// touchModified sets §5.5.5's unrefined dcterms:modified to now, in
// §5.5.4's UTC form, keeping exactly one.
func (p *pkgDoc) touchModified(now time.Time) {
	v := now.UTC().Format("2006-01-02T15:04:05Z")

	var ms []*etree.Element

	for _, m := range p.metas() {
		if !xmltree.HasAttr(m, "", "refines") && p.property(m) == dctermsVoc+"modified" {
			ms = append(ms, m)
		}
	}

	if m := keepFirst(ms, v); m != nil {
		setText(m, v)
		return
	}

	m := p.newMeta("property", p.spell(dctermsVoc, "modified"))
	m.SetText(v)
	p.appendMeta(m)
}
