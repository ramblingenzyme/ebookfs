package epub

import (
	"log/slog"
	"path"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/sliceutil"
	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
)

const (
	ncxNS        = "http://www.daisy.org/z3986/2005/ncx/"
	ncxMediaType = "application/x-dtbncx+xml"
)

// syncNCX copies a new title or author list into the NCX's docTitle and
// docAuthor, which reading systems that predate EPUB 3 show. The package
// document is authoritative, so an NCX that cannot be read is left alone and
// the edit goes ahead. ok is false when there is nothing to write.
func (b *Book) syncNCX(p *pkgDoc, title, authors bool, skip func(string) bool) (name string, data []byte, ok bool) {
	name = b.ncxPath(p)
	if name == "" || skip(name) {
		return "", nil, false
	}

	old, err := b.read(name, maxEntrySize)

	var doc *etree.Document
	if err == nil {
		doc, err = xmltree.Parse(old)
	}

	if err != nil {
		slog.Warn("epub: leaving the NCX as it is", "path", b.path, "entry", name, "error", err)
		return "", nil, false
	}

	if !b.editNCX(doc.Root(), title, authors) {
		return "", nil, false
	}

	data, err = doc.WriteToBytes()
	if err != nil || string(data) == string(old) {
		return "", nil, false
	}

	return name, data, true
}

// editNCX writes the title, the authors or both into the NCX root, and
// reports false if root is no NCX. An NCX that leaves out its namespace is
// edited too, as a package document that leaves out its own is read.
func (b *Book) editNCX(root *etree.Element, title, authors bool) bool {
	ns := root.NamespaceURI()
	if root.Tag != "ncx" || (ns != ncxNS && ns != "") {
		return false
	}

	if title {
		if t := xmltree.Child(root, ns, "docTitle"); t != nil {
			setDocText(t, ns, b.Title)
		}
	}

	if authors {
		syncDocAuthors(root, ns, sliceutil.FirstOf(b.Authors, func(a Author) string { return a.Name }))
	}

	return true
}

// ncxPath finds the NCX by OPF 2.0 §2.4.1.2's media type, since EPUB 3
// deprecates the spine's toc attribute.
func (b *Book) ncxPath(p *pkgDoc) string {
	for _, it := range p.manifestItems() {
		if mediaType(it) == ncxMediaType {
			return b.resolve(path.Dir(b.pkg), xmltree.Attr(it, "", "href"))
		}
	}

	return ""
}

// syncDocAuthors gives the NCX one docAuthor per author. One with none gains
// none. New ones follow the last docAuthor, since the NCX content model puts
// navMap after them.
func syncDocAuthors(root *etree.Element, ns string, authors []Author) {
	have := xmltree.Children(root, ns, "docAuthor")
	if len(have) == 0 {
		return
	}

	last := have[len(have)-1]

	for i, a := range authors {
		if i < len(have) {
			setDocText(have[i], ns, a.Name)
			continue
		}

		el := etree.NewElement(last.FullTag())
		setDocText(el, ns, a.Name)
		root.InsertChildAt(last.Index()+1, el)
		last = el
	}

	for _, el := range have[min(len(authors), len(have)):] {
		root.RemoveChild(el)
	}
}

func setDocText(el *etree.Element, ns, v string) {
	t := xmltree.Child(el, ns, "text")
	if t == nil {
		prefix := ""
		if el.Space != "" {
			prefix = el.Space + ":"
		}

		t = el.CreateElement(prefix + "text")
	}

	setText(t, v)
}
