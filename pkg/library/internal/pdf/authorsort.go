package pdf

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ramblingenzyme/ebookfs/internal/sliceutil"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

// sortSep is what calibre puts between authors in calibre:author_sort.
const sortSep = " & "

// splitSort gives each author their part of sort, the file's one author sort
// string, trusting it to be in author order as calibre writes it. One author
// takes it whole, so "Simon & Schuster" stays one name. If the parts do not
// match the authors in number, none gets a sort name.
func splitSort(names []string, sort string) []book.Author {
	parts := []string{sort}
	if len(names) > 1 {
		parts = strings.Split(sort, sortSep)
	}

	var out []book.Author

	for i, name := range names {
		a := book.Author{Name: name}
		if len(parts) == len(names) {
			a.SortName = parts[i]
		}

		out = append(out, a)
	}

	return withoutEchoes(out)
}

// joinSort is splitSort's inverse, or "" if no author has a sort name. An
// author without one is written by name, to keep the parts and authors equal in
// number.
func joinSort(authors []book.Author) string {
	if !slices.ContainsFunc(authors, func(a book.Author) bool { return a.SortName != "" }) {
		return ""
	}

	return strings.Join(sliceutil.Map(authors, func(a book.Author) string { return cmp.Or(a.SortName, a.Name) }), sortSep)
}

// withoutEchoes clears each sort name that only repeats the author's name,
// which is how joinSort writes an author without one.
func withoutEchoes(authors []book.Author) []book.Author {
	out := slices.Clone(authors)
	for i, a := range out {
		if a.SortName == a.Name {
			out[i].SortName = ""
		}
	}

	return out
}

func names(authors []book.Author) []string {
	return sliceutil.Map(authors, func(a book.Author) string { return a.Name })
}
