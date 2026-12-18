package pkgdoc

import (
	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/xml"
)

// metadata finds and creates the children of <metadata>. The deprecated OPF
// 2.0 §2.2 wrappers decide where every element is found and created, whatever
// the version.
type metadata struct{ md *etree.Element }

// children returns the meta elements, or the Dublin Core elements named tag.
func (m metadata) children(tag string) []*etree.Element {
	spaces := []string{dcNamespace, dc10Namespace}
	if tag == "meta" {
		spaces = []string{opfNamespace}
	}

	var out []*etree.Element

	for _, c := range m.md.ChildElements() {
		switch {
		case xml.Is(c, "dc-metadata", opfNamespace), xml.Is(c, "x-metadata", opfNamespace):
			out = append(out, xml.Children(c, tag, spaces...)...)
		case xml.Is(c, tag, spaces...):
			out = append(out, c)
		}
	}

	return out
}

// dcParent and metaParent return the wrapper the file uses, or <metadata> if
// it uses none. OPF 2.0 §2.2 makes the placement a MUST.
func (m metadata) dcParent() *etree.Element {
	if w := xml.Child(m.md, "dc-metadata", opfNamespace); w != nil {
		return w
	}

	return m.md
}

// metaParent creates x-metadata when the file has only dc-metadata, which is
// common. §2.2: "all other metadata elements, if any, must go into
// x-metadata".
func (m metadata) metaParent() *etree.Element {
	if w := xml.Child(m.md, "x-metadata", opfNamespace); w != nil {
		return w
	}

	if xml.Child(m.md, "dc-metadata", opfNamespace) == nil {
		return m.md
	}

	return m.md.CreateElement("x-metadata")
}

// primary is the first element with a non-empty value (§5.5.3.1.2 for the
// title), or the first if all are empty, since a write has to land somewhere.
// §5.5.2 requires non-empty values, so skipping an empty one recovers a book.
func (m metadata) primary(tag string) *etree.Element {
	els := m.children(tag)
	for _, e := range els {
		if text(e) != "" {
			return e
		}
	}

	if len(els) > 0 {
		return els[0]
	}

	return nil
}

func (m metadata) named(name string) []*etree.Element {
	var out []*etree.Element

	for _, e := range m.children("meta") {
		if attr(e, "name") == name {
			out = append(out, e)
		}
	}

	return out
}
