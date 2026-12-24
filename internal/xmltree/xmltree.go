// Package xmltree parses XML into an etree tree within fixed limits, and
// reads and edits it by namespace URI.
package xmltree

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/beevik/etree"
)

// Parse refuses a document past these. A document's size bounds neither:
// 16 MiB of empty elements is over a million etree nodes.
const (
	MaxElements = 262144
	MaxDepth    = 100
)

// Parse parses a well-formed document, keeping CDATA sections and every copy
// of a repeated attribute so a rewrite gives them back.
func Parse(data []byte) (*etree.Document, error) {
	return parse(data, nil, etree.WriteSettings{CanonicalText: true, CanonicalAttrVal: true})
}

// ParseXHTML is Parse that also knows HTML's named entities, such as &nbsp;,
// which XHTML allows without declaring them (EPUB 3.3 §6.1.2). It writes an
// empty element with an end tag, since a reading system that parses the page
// as HTML takes <div/> for an unclosed <div>.
func ParseXHTML(data []byte) (*etree.Document, error) {
	return parse(data, xml.HTMLEntity, etree.WriteSettings{CanonicalText: true, CanonicalAttrVal: true, CanonicalEndTags: true})
}

func parse(data []byte, entities map[string]string, ws etree.WriteSettings) (*etree.Document, error) {
	data = relabelUTF8(data)

	if err := checkShape(data, entities); err != nil {
		return nil, err
	}

	d := etree.NewDocument()
	d.ReadSettings = etree.ReadSettings{PreserveCData: true, PreserveDuplicateAttrs: true, Entity: entities}
	d.WriteSettings = ws

	if err := d.ReadFromBytes(data); err != nil {
		return nil, err
	}

	if d.Root() == nil {
		return nil, errors.New("no document element")
	}

	return d, nil
}

var latin1Decl = regexp.MustCompile(`(?i)^<\?xml[^>]*?\sencoding\s*=\s*["'](iso-8859-1|windows-1252)["']`)

// relabelUTF8 corrects the declaration of a UTF-8 document labelled Latin-1 or
// Windows-1252. An accented letter in either is almost never valid UTF-8, so
// the bytes are better evidence than the label. That does not hold for every
// encoding: short GBK text can be valid UTF-8.
func relabelUTF8(data []byte) []byte {
	m := latin1Decl.FindSubmatchIndex(data)
	if m == nil || !utf8.Valid(data) {
		return data
	}

	return slices.Concat(data[:m[2]], []byte("UTF-8"), data[m[3]:])
}

// checkShape enforces the limits before etree allocates a node. Its decoder
// has no CharsetReader, so it also refuses a declared encoding other than
// UTF-8, which etree would parse as UTF-8 anyway.
func checkShape(data []byte, entities map[string]string) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Entity = entities
	elements, depth := 0, 0

	for {
		tok, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		switch tok.(type) {
		case xml.StartElement:
			if elements++; elements > MaxElements {
				return fmt.Errorf("over %d elements", MaxElements)
			}

			if depth++; depth > MaxDepth {
				return fmt.Errorf("nested over %d deep", MaxDepth)
			}
		case xml.EndElement:
			depth--
		}
	}
}

// Is reports whether e has the namespace URI and local name.
func Is(e *etree.Element, space, local string) bool {
	return e.Tag == local && e.NamespaceURI() == space
}

// Child returns e's first child element with the namespace URI and local
// name, or nil.
func Child(e *etree.Element, space, local string) *etree.Element {
	for _, c := range e.ChildElements() {
		if Is(c, space, local) {
			return c
		}
	}

	return nil
}

// Children returns e's child elements with the namespace URI and local name.
func Children(e *etree.Element, space, local string) []*etree.Element {
	var out []*etree.Element

	for _, c := range e.ChildElements() {
		if Is(c, space, local) {
			out = append(out, c)
		}
	}

	return out
}

// FindAttr finds an attribute by namespace URI and local name. An unprefixed
// attribute is in no namespace, so space "" matches only those.
func FindAttr(e *etree.Element, space, local string) *etree.Attr {
	for i, a := range e.Attr {
		if a.Key != local || a.Space == "xmlns" {
			continue
		}

		if a.Space == "" && space == "" || a.Space != "" && a.NamespaceURI() == space {
			return &e.Attr[i]
		}
	}

	return nil
}

func Attr(e *etree.Element, space, local string) string {
	if a := FindAttr(e, space, local); a != nil {
		return a.Value
	}

	return ""
}

func HasAttr(e *etree.Element, space, local string) bool { return FindAttr(e, space, local) != nil }

// DelAttr removes every copy of an attribute.
func DelAttr(e *etree.Element, space, local string) {
	for a := FindAttr(e, space, local); a != nil; a = FindAttr(e, space, local) {
		e.RemoveAttr(a.FullKey())
	}
}

// Text returns the character data SetText replaces.
func Text(e *etree.Element) string {
	var b strings.Builder

	for _, t := range leadingText(e) {
		b.WriteString(t.Data)
	}

	return b.String()
}

// SetText replaces the character data before e's first child element with
// v. Comments among it stay. v takes the place of the first CDATA section,
// and keeps its wrapper, if there is one.
func SetText(e *etree.Element, v string) {
	text := leadingText(e)

	var keep *etree.CharData
	if i := slices.IndexFunc(text, (*etree.CharData).IsCData); i >= 0 {
		keep = text[i]
	} else if len(text) > 0 {
		keep = text[0]
	}

	for _, t := range text {
		if t != keep {
			e.RemoveChild(t)
		}
	}

	switch {
	case keep == nil && v != "":
		e.InsertChildAt(0, etree.NewText(v))
	case keep != nil && v == "":
		e.RemoveChild(keep)
	case keep != nil:
		keep.SetData(v)
	}
}

// leadingText returns the character data before e's first child element,
// skipping comments.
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

// CheckText refuses a string XML 1.0 cannot represent: invalid UTF-8, or a
// rune outside §2.2's Char production, such as a control character other
// than tab, newline or carriage return.
func CheckText(s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("value %q is not valid UTF-8", s)
	}

	if i := strings.IndexFunc(s, func(r rune) bool { return !isChar(r) }); i >= 0 {
		return fmt.Errorf("value %q holds %U, which XML 1.0 cannot represent", s, []rune(s[i:])[0])
	}

	return nil
}

func isChar(r rune) bool {
	switch {
	case r == 0x9, r == 0xA, r == 0xD:
		return true
	case r < 0x20, r > 0xD7FF && r < 0xE000, r == 0xFFFE, r == 0xFFFF:
		return false
	}

	return r <= 0x10FFFF
}
