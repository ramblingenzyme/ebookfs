// Package xml holds the XML rules more than one epub document format needs. A
// rule only one format needs lives with that format.
package xml

import (
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/beevik/etree"
)

// Collapse is the whitespace normalization XML 1.0 §3.3.3 requires of a reader.
// Neither encoding/xml nor etree applies it.
func Collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// Qualify takes an xmlns prefix, not a vocabulary prefix such as the "dcterms:"
// in a property value.
func Qualify(prefix, tag string) string {
	if prefix == "" {
		return tag
	}

	return prefix + ":" + tag
}

// ResolveHref returns the container path an href in a document at baseDir
// names, dropping any fragment.
//
// It returns only the decoded form, which is what a conforming file means. A
// caller looking the result up as a zip entry misses a producer's literally
// encoded name, which ocf.AttrURL handles.
func ResolveHref(baseDir, href string) string {
	ref, err := url.Parse(href)
	if err != nil {
		return path.Join(baseDir, href) // malformed reference: best-effort literal join
	}

	root := path.Clean("/" + baseDir)
	if root != "/" {
		root += "/"
	}

	resolved := (&url.URL{Path: root}).ResolveReference(ref)

	return strings.TrimPrefix(resolved.Path, "/")
}

// SetText replaces the text etree's Text reads: the character data after e's
// start tag, up to its first child element. Comments among it stay, where
// etree's SetText stops at the first one and leaves the old text after it.
// Text that was CDATA stays CDATA unless value holds "]]>", which would end
// the section early.
func SetText(e *etree.Element, value string) {
	text := leadingText(e)
	at, cdata := 0, false

	if len(text) > 0 {
		at = text[0].Index()
	}

	for _, t := range text {
		cdata = cdata || t.IsCData()
		e.RemoveChild(t)
	}

	switch {
	case value == "":
	case cdata && !strings.Contains(value, "]]>"):
		e.InsertChildAt(at, etree.NewCData(value))
	default:
		e.InsertChildAt(at, etree.NewText(value))
	}
}

func leadingText(e *etree.Element) []*etree.CharData {
	var text []*etree.CharData

	for _, t := range e.Child {
		switch t := t.(type) {
		case *etree.CharData:
			text = append(text, t)
		case *etree.Comment:
		default:
			return text
		}
	}

	return text
}

// Is reports whether e is named local in one of spaces, compared by namespace
// URI. An element in no namespace, or under an undeclared prefix, matches any
// of them, so a file that leaves its namespace undeclared still reads.
func Is(e *etree.Element, local string, spaces ...string) bool {
	if e.Tag != local {
		return false
	}

	uri := e.NamespaceURI()

	return uri == "" || slices.Contains(spaces, uri)
}

func Child(e *etree.Element, local string, spaces ...string) *etree.Element {
	if cs := Children(e, local, spaces...); len(cs) > 0 {
		return cs[0]
	}

	return nil
}

func Children(e *etree.Element, local string, spaces ...string) []*etree.Element {
	var out []*etree.Element

	for _, c := range e.ChildElements() {
		if Is(c, local, spaces...) {
			out = append(out, c)
		}
	}

	return out
}
