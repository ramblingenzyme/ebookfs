package epub

import (
	"slices"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/sliceutil"
)

// field is one Metadata field as Save sees it. The title and sort title are
// one field, since dc:title carries the sort as a refinement or attribute.
type field struct {
	differs func(had, want *Metadata) bool
	values  func(m *Metadata) []string
	write   func(p *pkgDoc, m *Metadata)
}

var fields = []field{
	{
		differs: func(h, w *Metadata) bool { return h.Title != w.Title || h.SortTitle != w.SortTitle },
		values:  func(m *Metadata) []string { return []string{m.Title, m.SortTitle} },
		write:   (*pkgDoc).writeTitle,
	},
	{
		differs: func(h, w *Metadata) bool { return !slices.Equal(h.Authors, w.Authors) },
		values: func(m *Metadata) []string {
			var out []string
			for _, a := range m.Authors {
				out = append(out, a.Name, a.SortName)
			}

			return out
		},
		write: (*pkgDoc).writeAuthors,
	},
	{
		differs: func(h, w *Metadata) bool { return !seriesEqual(h.Series, w.Series) },
		values: func(m *Metadata) []string {
			if m.Series == nil {
				return nil
			}

			return []string{m.Series.Name, m.Series.Index}
		},
		write: func(p *pkgDoc, m *Metadata) { p.series().write(m.Series) },
	},
	single("description", func(m *Metadata) *string { return &m.Description }),
	single("language", func(m *Metadata) *string { return &m.Language }),
	single("publisher", func(m *Metadata) *string { return &m.Publisher }),
	single("rights", func(m *Metadata) *string { return &m.Rights }),
	{
		differs: func(h, w *Metadata) bool { return !slices.Equal(h.Subjects, w.Subjects) },
		values:  func(m *Metadata) []string { return m.Subjects },
		write:   (*pkgDoc).writeSubjects,
	},
	{
		differs: func(h, w *Metadata) bool { return !slices.Equal(h.Contributors, w.Contributors) },
		values: func(m *Metadata) []string {
			var out []string
			for _, c := range m.Contributors {
				out = append(out, c.Name, c.Role)
			}

			return out
		},
		write: (*pkgDoc).writeContributors,
	},
}

// single is a Dublin Core element read as single-valued
// (adrs/0027-single-valued-dublin-core.md).
func single(local string, get func(*Metadata) *string) field {
	return field{
		differs: func(h, w *Metadata) bool { return *get(h) != *get(w) },
		values:  func(m *Metadata) []string { return []string{*get(m)} },
		write:   func(p *pkgDoc, m *Metadata) { p.writeSingle(local, *get(m)) },
	}
}

func seriesEqual(a, b *Series) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

// writeSingle edits the primary element: the first non-empty one, else the
// first. Extras stay as they are.
func (p *pkgDoc) writeSingle(local, v string) {
	els := p.dcs(local)

	primary := slices.IndexFunc(els, func(e *etree.Element) bool { return text(e) != "" })
	if primary < 0 && len(els) > 0 {
		primary = 0
	}

	switch {
	case primary >= 0:
		setText(els[primary], v)
	case v != "":
		p.placeRun(local, nil, []*etree.Element{p.newDC(local, v)})
	}
}

// writeTitle leaves the primary title as the only dc:title, since a
// multipart title's segments do not survive a new title (§5.5.3.1.2).
func (p *pkgDoc) writeTitle(m *Metadata) {
	titles := p.dcs("title")

	primary := p.primaryTitle()
	if primary == nil && len(titles) > 0 {
		primary = titles[0]
	}

	for _, t := range titles {
		if t != primary {
			p.drop(t)
		}
	}

	if primary == nil {
		primary = p.newDC("title", "")
		p.placeRun("title", nil, []*etree.Element{primary})
	}

	setText(primary, m.Title)
	p.sortTitle(primary).write(m.SortTitle)
}

// writeAuthors reconciles creators by name. Every author written gains aut if
// missing, so a role-less creator stops resting on isAuthor's reading. A
// creator in another role keeps that role beside aut (D.3.10).
// A renamed author is a new person, so the old element goes with all its
// refinements.
func (p *pkgDoc) writeAuthors(m *Metadata) {
	want := sliceutil.FirstOf(m.Authors, func(a Author) string { return a.Name })

	var authors, others []*etree.Element

	for _, c := range nonEmpty(p.dcs("creator")) {
		if isAuthor(p.roles(c, "creator").read()) {
			authors = append(authors, c)
		} else {
			others = append(others, c)
		}
	}

	els := p.creatorsFor(want, authors, others)
	p.placeRun("creator", authors, els)

	for i, a := range want {
		if roles := p.roles(els[i], "creator"); !slices.Contains(roles.read(), "aut") {
			roles.write(append(roles.read(), "aut"))
		}

		p.sortName(els[i], "creator").write(a.SortName)
	}
}

// creatorsFor matches each author to a creator, an author first, creating
// one where none matches.
func (p *pkgDoc) creatorsFor(want []Author, authors, others []*etree.Element) []*etree.Element {
	used := map[*etree.Element]bool{}
	els := make([]*etree.Element, len(want))

	for i, a := range want {
		named := func(e *etree.Element) bool { return text(e) == a.Name }
		if els[i] = take(authors, used, named); els[i] == nil {
			els[i] = take(others, used, named)
		}

		if els[i] == nil {
			els[i] = p.newDC("creator", a.Name)
		}
	}

	return els
}

// writeContributors reconciles contributors by name, preferring an element
// that already has the wanted roles. EPUB 3 gives each person one element
// with a role refinement per role. EPUB 2's opf:role holds one role, so
// there each role is its own element.
func (p *pkgDoc) writeContributors(m *Metadata) {
	want := p.people(m.Contributors)
	old := nonEmpty(p.dcs("contributor"))

	used := map[*etree.Element]bool{}
	els := make([]*etree.Element, len(want))

	for i, w := range want {
		els[i] = take(old, used, func(e *etree.Element) bool {
			return text(e) == w.name && slices.Equal(p.roles(e, "contributor").read(), w.roles)
		})
	}

	for i, w := range want {
		if els[i] == nil {
			els[i] = take(old, used, func(e *etree.Element) bool { return text(e) == w.name })
		}

		if els[i] == nil {
			els[i] = p.newDC("contributor", w.name)
		}
	}

	p.placeRun("contributor", old, els)

	for i, w := range want {
		if roles := p.roles(els[i], "contributor"); !slices.Equal(roles.read(), w.roles) {
			roles.write(w.roles)
		}
	}
}

type person struct {
	name  string
	roles []string
}

// people groups contributors into the elements that hold them, dropping a
// repeated name and role, as
// adrs/0037-a-repeated-value-in-a-list-field-counts-once-at-its-first-position.md
// requires.
func (p *pkgDoc) people(cs []Contributor) []person {
	var out []person

	merge := p.epub3()

	for _, c := range sliceutil.FirstOf(cs, func(c Contributor) Contributor { return c }) {
		i := slices.IndexFunc(out, func(o person) bool { return o.name == c.Name })
		if !merge || i < 0 {
			out = append(out, person{name: c.Name})
			i = len(out) - 1
		}

		if c.Role != "" {
			out[i].roles = append(out[i].roles, c.Role)
		}
	}

	return out
}

// writeSubjects reconciles subjects by text, so a kept subject keeps its
// authority and term refinements (§5.5.3.2.5).
func (p *pkgDoc) writeSubjects(m *Metadata) {
	want := sliceutil.FirstOf(m.Subjects, func(s string) string { return s })
	old := nonEmpty(p.dcs("subject"))

	used := map[*etree.Element]bool{}
	els := make([]*etree.Element, len(want))

	for i, s := range want {
		if els[i] = take(old, used, func(e *etree.Element) bool { return text(e) == s }); els[i] == nil {
			els[i] = p.newDC("subject", s)
		}
	}

	p.placeRun("subject", old, els)
}

func take(pool []*etree.Element, used map[*etree.Element]bool, match func(*etree.Element) bool) *etree.Element {
	for _, e := range pool {
		if !used[e] && match(e) {
			used[e] = true
			return e
		}
	}

	return nil
}

// writeCollection keeps the first named series collection, so refinements
// the package does not manage stay on it, and drops the rest. A series with
// no name is written as none, since a reader skips an unnamed collection.
func (p *pkgDoc) writeCollection(cols []*etree.Element, s *Series) {
	var keep *etree.Element

	if s != nil && s.Name != "" {
		if i := slices.IndexFunc(cols, func(c *etree.Element) bool { return text(c) != "" }); i >= 0 {
			keep = cols[i]
		} else {
			keep = p.newMeta("property", "belongs-to-collection")
			p.appendMeta(keep)
			p.addRefinement(keep, "series", "collection-type", "", "series")
		}

		setText(keep, s.Name)
		p.setRefinement(keep, "series", "group-position", s.Index)
	}

	for _, c := range cols {
		if c != keep {
			p.drop(c)
		}
	}
}
