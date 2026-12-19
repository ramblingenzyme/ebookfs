package epub

import (
	"strconv"
	"strings"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
)

// setText is xmltree.SetText that gives up a CDATA wrapper when v holds
// "]]>", which would end the section early.
func setText(e *etree.Element, v string) {
	if strings.Contains(v, "]]>") {
		for i, t := range e.Child {
			if cd, ok := t.(*etree.CharData); ok && cd.IsCData() {
				e.RemoveChildAt(i)
				e.InsertChildAt(i, etree.NewText(cd.Data))
			}
		}
	}

	xmltree.SetText(e, v)
}

// insert follows el with a newline, and remove takes the whitespace after
// el, so repeated edits keep the layout and do not grow the document.
func insert(parent *etree.Element, el *etree.Element, at int) {
	parent.InsertChildAt(at, el)
	parent.InsertChildAt(at+1, etree.NewText("\n"))
}

func remove(el *etree.Element) {
	parent := el.Parent()
	if parent == nil {
		return
	}

	i := el.Index()
	if parent.RemoveChildAt(i); spaceAt(parent, i) {
		parent.RemoveChildAt(i)
	}
}

// insertAfter puts toks after ref on a new line, indented as ref's line is.
func insertAfter(ref etree.Token, toks ...etree.Token) {
	parent, i := ref.Parent(), ref.Index()
	indent := "\n"

	if i > 0 && spaceAt(parent, i-1) {
		ws, _ := parent.Child[i-1].(*etree.CharData)
		indent += ws.Data[strings.LastIndex(ws.Data, "\n")+1:]
	}

	insertTokens(parent, i+1, append([]etree.Token{etree.NewText(indent)}, toks...))
}

func insertTokens(parent *etree.Element, at int, toks []etree.Token) {
	for j, t := range toks {
		parent.InsertChildAt(at+j, t)
	}
}

// lift takes a run out of its parent and leaves an empty placeholder where it
// stood.
func lift(run []etree.Token) etree.Token {
	mark := etree.NewText("")
	run[0].Parent().InsertChildAt(run[0].Index(), mark)

	for _, t := range run {
		t.Parent().RemoveChildAt(t.Index())
	}

	return mark
}

// removeRun takes a run out of its parent with the whitespace after it, as
// remove does for one element.
func removeRun(run []etree.Token) {
	mark := lift(run)
	parent, i := mark.Parent(), mark.Index()

	if parent.RemoveChildAt(i); spaceAt(parent, i) {
		parent.RemoveChildAt(i)
	}
}

func child(parent *etree.Element, i int) etree.Token {
	if i >= len(parent.Child) {
		return nil
	}

	return parent.Child[i]
}

func spaceAt(parent *etree.Element, i int) bool {
	if i >= len(parent.Child) {
		return false
	}

	// etree flags whitespace only on parsed text, so text this package
	// inserted is checked by content.
	cd, ok := parent.Child[i].(*etree.CharData)

	return ok && !cd.IsCData() && cd.Data != "" && strings.Trim(cd.Data, " \t\r\n") == ""
}

// lookupPrefix returns a prefix bound to uri in el's scope, skipping one a
// nearer declaration rebinds.
func lookupPrefix(el *etree.Element, uri string) string {
	seen := map[string]bool{}

	for ; el != nil; el = el.Parent() {
		for _, a := range el.Attr {
			if a.Space != "xmlns" || seen[a.Key] {
				continue
			}

			seen[a.Key] = true
			if a.Value == uri {
				return a.Key
			}
		}
	}

	return ""
}

// declare binds uri on el to base, or to base2, base3 and so on if base is
// taken in el's scope.
func declare(el *etree.Element, base, uri string) string {
	name := base
	for n := 2; bound(el, name); n++ {
		name = base + strconv.Itoa(n)
	}

	el.CreateAttr("xmlns:"+name, uri)

	return name
}

func bound(el *etree.Element, prefix string) bool {
	for ; el != nil; el = el.Parent() {
		for _, a := range el.Attr {
			if a.Space == "xmlns" && a.Key == prefix {
				return true
			}
		}
	}

	return false
}
