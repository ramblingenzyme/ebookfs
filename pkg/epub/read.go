package epub

import (
	"slices"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/identifier"
	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
)

func readMetadata(p *pkgDoc) Metadata {
	title, name := p.primaryTitle(), ""
	if title != nil {
		name = text(title)
	}

	return Metadata{
		Title:        name,
		SortTitle:    p.sortTitle(title).read(),
		Authors:      p.authors(),
		Series:       p.series().read(),
		Description:  firstText(p.dcs("description")),
		Language:     firstText(p.dcs("language")),
		Publisher:    firstText(p.dcs("publisher")),
		Rights:       firstText(p.dcs("rights")),
		Subjects:     p.subjects(),
		Contributors: p.contributors(),
	}
}

// primaryTitle returns the non-empty dc:title that §5.5.3.1.2's title-type
// marks "main", else the first non-empty one, else nil.
func (p *pkgDoc) primaryTitle() *etree.Element {
	var first *etree.Element

	for _, t := range p.dcs("title") {
		if text(t) == "" {
			continue
		}

		if p.refinement(t, metaVocab+"title-type") == "main" {
			return t
		}

		if first == nil {
			first = t
		}
	}

	return first
}

func isAuthor(roles []string) bool { return len(roles) == 0 || slices.Contains(roles, "aut") }

func (p *pkgDoc) authors() []Author {
	var out []Author

	for _, c := range nonEmpty(p.dcs("creator")) {
		if isAuthor(p.roles(c, "creator").read()) {
			out = append(out, Author{Name: text(c), SortName: p.sortName(c, "creator").read()})
		}
	}

	return out
}

// contributors reads dc:contributor alone. A dc:creator in a role other than
// author is kept in the file but is neither field.
func (p *pkgDoc) contributors() []Contributor {
	out := []Contributor{}

	for _, c := range nonEmpty(p.dcs("contributor")) {
		roles := p.roles(c, "contributor").read()
		if len(roles) == 0 {
			roles = []string{""}
		}

		for _, r := range roles {
			out = append(out, Contributor{Name: text(c), Role: r})
		}
	}

	return out
}

func (p *pkgDoc) subjects() []string {
	out := []string{}

	for _, s := range nonEmpty(p.dcs("subject")) {
		out = append(out, text(s))
	}

	return out
}

// seriesCollections returns the belongs-to-collection metas whose
// collection-type is "series" with no scheme. D.3.4 defines its values only
// "when no scheme is specified", so a schemed series is another vocabulary's.
// D.3.3 lets a collection refine another, so a series nested in a set counts.
// One refining anything else describes that, not the publication.
func (p *pkgDoc) seriesCollections() []*etree.Element {
	var cols []*etree.Element

	ids := map[string]bool{}

	for _, m := range p.metas() {
		if p.property(m) == metaVocab+"belongs-to-collection" {
			cols = append(cols, m)
			ids[elementID(m)] = true
		}
	}

	var out []*etree.Element

	for _, m := range cols {
		if id := refinedID(m); id != "" && !ids[id] {
			continue
		}

		if p.refinement(m, metaVocab+"collection-type", "") == "series" {
			out = append(out, m)
		}
	}

	return out
}

// readPubdate prefers OPF 2.0's opf:event="publication". Otherwise only a
// lone untagged date is taken, since §5.5.3.2.4 allows one dc:date and two
// leave no way to choose.
func readPubdate(p *pkgDoc) string {
	var untagged []string

	for _, d := range p.dcs("date") {
		v := text(d)
		if v == "" {
			continue
		}

		switch legacyAttr(d, "event") {
		case "publication":
			return v
		case "":
			untagged = append(untagged, v)
		}
	}

	if len(untagged) == 1 {
		return untagged[0]
	}

	return ""
}

// onixIdentifierTypes maps ONIX code list 5, which D.3.8's identifier-type
// draws on, to the schemes the other places a file names one use.
var onixIdentifierTypes = map[string]string{"02": "isbn", "15": "isbn", "06": "doi"}

func readIdentifiers(p *pkgDoc) map[string]string {
	ids := identifier.Set{}

	for _, el := range p.dcs("identifier") {
		ids.Add(text(el), elementID(el),
			onixIdentifierTypes[p.refinement(el, metaVocab+"identifier-type", onixIDTypes)],
			p.refinement(el, metaVocab+"identifier-type", ""),
			legacyAttr(el, "scheme"))
	}

	return ids
}

// nonEmpty drops the elements whose text is empty, which §5.5.2 makes
// invalid and this package skips.
func nonEmpty(els []*etree.Element) []*etree.Element {
	return slices.DeleteFunc(els, func(e *etree.Element) bool { return text(e) == "" })
}

func firstText(els []*etree.Element) string {
	for _, e := range els {
		if v := text(e); v != "" {
			return v
		}
	}

	return ""
}

func firstContent(metas []*etree.Element) string {
	for _, m := range metas {
		if v := collapse(xmltree.Attr(m, "", "content")); v != "" {
			return v
		}
	}

	return ""
}
