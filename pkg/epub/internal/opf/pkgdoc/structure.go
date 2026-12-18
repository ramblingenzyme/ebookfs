package pkgdoc

import (
	"strings"

	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/xml"
)

type Item struct {
	ID         string
	Href       string
	MediaType  string
	Properties string
}

// Ref is a <guide> reference, the OPF 2.0 §2.6 pointer kept by §5.9.4.
type Ref struct{ Type, Href string }

func (d *Doc) Manifest() []Item {
	m := xml.Child(d.pkg, "manifest", opfNamespace)
	if m == nil {
		return nil
	}

	var out []Item
	for _, it := range xml.Children(m, "item", opfNamespace) {
		out = append(out, Item{
			ID: attr(it, "id"),
			// Trimmed, not collapsed: collapsing could rewrite a filename.
			Href:       strings.TrimSpace(it.SelectAttrValue("href", "")),
			MediaType:  attr(it, "media-type"),
			Properties: attr(it, "properties"),
		})
	}

	return out
}

func (d *Doc) Guide() []Ref {
	g := xml.Child(d.pkg, "guide", opfNamespace)
	if g == nil {
		return nil
	}

	var out []Ref
	for _, r := range xml.Children(g, "reference", opfNamespace) {
		out = append(out, Ref{
			Type: attr(r, "type"),
			Href: strings.TrimSpace(r.SelectAttrValue("href", "")),
		})
	}

	return out
}

func (d *Doc) SpineFirst() string {
	spine := xml.Child(d.pkg, "spine", opfNamespace)
	if spine == nil {
		return ""
	}

	first := xml.Child(spine, "itemref", opfNamespace)
	if first == nil {
		return ""
	}

	return attr(first, "idref")
}
