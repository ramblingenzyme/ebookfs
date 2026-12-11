package xmp

import (
	"cmp"
	"encoding/xml"
	"maps"
	"slices"
	"strings"

	"github.com/beevik/etree"
)

func rdf(local string) xml.Name { return xml.Name{Space: NSRDF, Local: local} }

func is(e *etree.Element, name xml.Name) bool {
	return e.Tag == name.Local && e.NamespaceURI() == name.Space
}

func attrName(a etree.Attr) xml.Name { return xml.Name{Space: a.NamespaceURI(), Local: a.Key} }

func children(e *etree.Element, name xml.Name) []*etree.Element {
	var out []*etree.Element

	for c := range e.ChildElementsSeq() {
		if is(c, name) {
			out = append(out, c)
		}
	}

	return out
}

func child(e *etree.Element, name xml.Name) *etree.Element {
	for c := range e.ChildElementsSeq() {
		if is(c, name) {
			return c
		}
	}

	return nil
}

func attr(e *etree.Element, name xml.Name) (string, bool) {
	for _, a := range e.Attr {
		if attrName(a) == name {
			return a.Value, true
		}
	}

	return "", false
}

// text includes what follows a comment, which Element.Text stops at.
func text(e *etree.Element) string {
	var b strings.Builder

	for _, t := range e.Child {
		if c, ok := t.(*etree.CharData); ok {
			b.WriteString(c.Data)
		}
	}

	return b.String()
}

// items reads a property element: an array's items, a URI, or one simple
// value.
func items(prop *etree.Element) []Item {
	if v, ok := attr(prop, rdf("resource")); ok {
		return []Item{{Value: v}}
	}

	for _, kind := range []string{"Alt", "Bag", "Seq"} {
		if arr := child(prop, rdf(kind)); arr != nil {
			return arrayItems(arr, kind == "Alt")
		}
	}

	return []Item{itemOf(prop)}
}

func arrayItems(arr *etree.Element, alt bool) []Item {
	var out []Item

	for _, li := range children(arr, rdf("li")) {
		if alt && li.SelectAttrValue("xml:lang", "") == "x-default" {
			out = slices.Insert(out, 0, itemOf(li))
		} else {
			out = append(out, itemOf(li))
		}
	}

	return out
}

// itemOf reads a value and its qualifiers. A qualified value (§7.8) is a
// resource, written inline with rdf:parseType="Resource" or as a nested
// rdf:Description, whose rdf:value is the value and whose other properties,
// as elements or attributes, are the qualifiers.
func itemOf(e *etree.Element) Item {
	res := e
	if d := child(e, rdf("Description")); d != nil {
		res = d
	}

	q := map[xml.Name]string{}

	for _, a := range res.Attr {
		if n := attrName(a); n.Space != "" && n.Space != NSRDF {
			q[n] = a.Value
		}
	}

	for c := range res.ChildElementsSeq() {
		if n := (xml.Name{Space: c.NamespaceURI(), Local: c.Tag}); n != rdf("value") {
			q[n] = text(c)
		}
	}

	return Item{Value: valueOf(e), Qualifiers: q}
}

// valueOf reads simple text, or the rdf:value of a qualified one (§7.8).
func valueOf(e *etree.Element) string {
	if v := child(e, rdf("value")); v != nil {
		return text(v)
	}

	if d := child(e, rdf("Description")); d != nil {
		if v, ok := attr(d, rdf("value")); ok {
			return v
		}

		return valueOf(d)
	}

	return text(e)
}

func removeProperties(d *etree.Element, props []Property) {
	for _, p := range props {
		d.Attr = slices.DeleteFunc(d.Attr, func(a etree.Attr) bool { return attrName(a) == p.Name })

		for _, c := range children(d, p.Name) {
			d.RemoveChild(c)
		}
	}
}

func writeProperty(d *etree.Element, prop Property) {
	el := d.CreateElement(prefixed(prop.Name))

	switch prop.Form {
	case Simple:
		writeSimple(el, prop)
	case Alt:
		li := el.CreateElement("rdf:Alt").CreateElement("rdf:li")
		li.CreateAttr("xml:lang", "x-default")
		li.SetText(prop.Values[0])
	case Bag:
		writeArray(el.CreateElement("rdf:Bag"), prop.Values)
	case Seq:
		writeArray(el.CreateElement("rdf:Seq"), prop.Values)
	}
}

func writeSimple(el *etree.Element, prop Property) {
	if prop.Qualifiers == nil {
		el.SetText(prop.Values[0])

		return
	}

	el.CreateAttr("rdf:parseType", "Resource")
	el.CreateElement("rdf:value").SetText(prop.Values[0])

	// In name order, so the same edit always writes the same bytes.
	for _, n := range slices.SortedFunc(maps.Keys(prop.Qualifiers), func(a, b xml.Name) int {
		return cmp.Or(strings.Compare(a.Space, b.Space), strings.Compare(a.Local, b.Local))
	}) {
		el.CreateElement(prefixed(n)).SetText(prop.Qualifiers[n])
	}
}

func writeArray(arr *etree.Element, values []string) {
	for _, v := range values {
		arr.CreateElement("rdf:li").SetText(v)
	}
}

// prefixed names n by the prefix describe binds its namespace to.
func prefixed(n xml.Name) string { return prefixes[n.Space] + ":" + n.Local }
