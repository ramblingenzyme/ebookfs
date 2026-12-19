package epub

import (
	"slices"
	"strings"

	"github.com/beevik/etree"
)

// inStep is one value the package document can hold in several encodings,
// such as a sort name in a file-as refinement and in an opf:file-as attribute.
// Reading and writing both go through it, so they agree on which encodings
// exist and which one wins. A read takes the first encoding holding a value.
// A write updates every encoding the file has, and the native one even where
// the file lacks it
// (adrs/0036-epub-writes-keep-every-encoding-of-a-field-in-step.md).
//
// encodings lists the EPUB 3 native first, and native indexes the one this
// document's version writes.
type inStep[T any] struct {
	encodings []encoding[T]
	native    int
}

// encoding is one place a value lives. get reports false where it holds no
// value, and present whether the file has the encoding at all, even empty.
type encoding[T any] struct {
	get     func() (T, bool)
	set     func(T)
	present func() bool
}

func (s inStep[T]) read() T {
	for _, e := range s.encodings {
		if v, ok := e.get(); ok {
			return v
		}
	}

	var zero T

	return zero
}

func (s inStep[T]) write(v T) {
	write := make([]bool, len(s.encodings))
	for i, e := range s.encodings {
		write[i] = i == s.native || e.present()
	}

	for i, e := range s.encodings {
		if write[i] {
			e.set(v)
		}
	}
}

// native returns the index of the encoding this document writes natively:
// the first in EPUB 3, else epub2.
func (p *pkgDoc) native(epub2 int) int {
	if p.epub3() {
		return 0
	}

	return epub2
}

// sortName is a creator's or contributor's sort name: a D.3.6 file-as
// refinement natively in EPUB 3, an OPF 2.0 §2.2.2 opf:file-as attribute in
// EPUB 2.
func (p *pkgDoc) sortName(el *etree.Element, kind string) inStep[string] {
	return inStep[string]{
		encodings: []encoding[string]{p.refinementEncoding(el, kind, "file-as"), p.legacyEncoding(el, "file-as")},
		native:    p.native(1),
	}
}

// sortTitle is the sort of title, which may be nil: its file-as refinement
// natively in EPUB 3, calibre's meta in EPUB 2. OPF 2.0 §2.2 gives
// opf:file-as to creator and contributor only, so a title's attribute is kept
// in step but never added.
func (p *pkgDoc) sortTitle(title *etree.Element) inStep[string] {
	calibre := p.calibreEncoding(calibreTitleSort)
	if title == nil {
		return inStep[string]{encodings: []encoding[string]{calibre}}
	}

	return inStep[string]{
		encodings: []encoding[string]{p.refinementEncoding(title, "title", "file-as"), p.legacyEncoding(title, "file-as"), calibre},
		native:    p.native(2),
	}
}

// roles is el's MARC relator codes: D.3.10 role refinements natively in
// EPUB 3, each code once, and an opf:role attribute in EPUB 2. The attribute
// holds one role, so writing any other number removes it.
func (p *pkgDoc) roles(el *etree.Element, kind string) inStep[[]string] {
	return inStep[[]string]{encodings: []encoding[[]string]{p.roleRefinements(el, kind), p.roleAttr(el)}, native: p.native(1)}
}

func (p *pkgDoc) roleRefinements(el *etree.Element, kind string) encoding[[]string] {
	return encoding[[]string]{
		get: func() ([]string, bool) {
			var roles []string

			for _, m := range p.refinements(el, metaVocab+"role") {
				if s := p.scheme(m); s != "" && s != relators {
					continue
				}

				if r := text(m); r != "" && !slices.Contains(roles, r) {
					roles = append(roles, r)
				}
			}

			return roles, len(roles) > 0
		},
		set: func(roles []string) {
			for _, m := range p.refinements(el, metaVocab+"role") {
				remove(m)
			}

			for _, r := range roles {
				p.addRefinement(el, kind, "role", p.spell(marcVoc, "relators"), r)
			}
		},
		present: func() bool { return len(p.refinements(el, metaVocab+"role")) > 0 },
	}
}

func (p *pkgDoc) roleAttr(el *etree.Element) encoding[[]string] {
	return encoding[[]string]{
		get: func() ([]string, bool) {
			r := legacyAttr(el, "role")
			return []string{r}, r != ""
		},
		set: func(roles []string) {
			one := ""
			if len(roles) == 1 {
				one = roles[0]
			}

			p.setLegacyAttr(el, "role", one)
		},
		present: func() bool { return findLegacyAttr(el, "role") != nil },
	}
}

// series is the book's series: a D.3.7 belongs-to-collection natively in
// EPUB 3, calibre's metas in EPUB 2.
func (p *pkgDoc) series() inStep[*Series] {
	collection := encoding[*Series]{
		get:     p.collectionSeries,
		set:     func(s *Series) { p.writeCollection(p.seriesCollections(), s) },
		present: func() bool { return len(p.seriesCollections()) > 0 },
	}

	calibre := encoding[*Series]{
		get: func() (*Series, bool) {
			name := firstContent(p.namedMetas(calibreSeries))
			if name == "" {
				return nil, false
			}

			return &Series{Name: name, Index: firstContent(p.namedMetas(calibreSeriesIndex))}, true
		},
		set: func(s *Series) {
			name, index := "", ""
			if s != nil && s.Name != "" {
				name, index = s.Name, calibreIndex(s.Index)
			}

			p.setCalibre(calibreSeries, name)
			p.setCalibre(calibreSeriesIndex, index)
		},
		present: func() bool { return len(p.namedMetas(calibreSeries))+len(p.namedMetas(calibreSeriesIndex)) > 0 },
	}

	return inStep[*Series]{encodings: []encoding[*Series]{collection, calibre}, native: p.native(1)}
}

// collectionSeries reads the first named series collection. One with no
// position borrows calibre's index only when calibre names the same series,
// since otherwise the index numbers another one.
func (p *pkgDoc) collectionSeries() (*Series, bool) {
	for _, c := range p.seriesCollections() {
		if name := text(c); name != "" {
			index := p.refinement(c, metaVocab+"group-position")
			if index == "" && firstContent(p.namedMetas(calibreSeries)) == name {
				index = firstContent(p.namedMetas(calibreSeriesIndex))
			}

			return &Series{Name: name, Index: index}, true
		}
	}

	return nil, false
}

// calibreIndex cuts an index to the two levels calibre's series_index, a
// number, can hold.
func calibreIndex(index string) string {
	parts := strings.SplitN(index, ".", 3)
	return strings.Join(parts[:min(len(parts), 2)], ".")
}

func (p *pkgDoc) refinementEncoding(el *etree.Element, kind, prop string) encoding[string] {
	return encoding[string]{
		get: func() (string, bool) {
			v := p.refinement(el, metaVocab+prop)
			return v, v != ""
		},
		set:     func(v string) { p.setRefinement(el, kind, prop, v) },
		present: func() bool { return len(p.refinements(el, metaVocab+prop)) > 0 },
	}
}

func (p *pkgDoc) legacyEncoding(el *etree.Element, local string) encoding[string] {
	return encoding[string]{
		get: func() (string, bool) {
			v := legacyAttr(el, local)
			return v, v != ""
		},
		set:     func(v string) { p.setLegacyAttr(el, local, v) },
		present: func() bool { return findLegacyAttr(el, local) != nil },
	}
}

func (p *pkgDoc) calibreEncoding(name string) encoding[string] {
	return encoding[string]{
		get: func() (string, bool) {
			v := firstContent(p.namedMetas(name))
			return v, v != ""
		},
		set:     func(v string) { p.setCalibre(name, v) },
		present: func() bool { return len(p.namedMetas(name)) > 0 },
	}
}
