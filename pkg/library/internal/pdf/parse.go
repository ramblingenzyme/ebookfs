// Package pdf translates between pkg/pdf and the library's book model. It also
// applies rules of ebookfs's own:
//
//   - A PDF stating no author is by book.UnknownAuthor. The file is not
//     changed.
//   - A PDF stating no title fails with formats.ErrNoTitle, and ingest writes
//     one into the file.
//   - calibre's one author sort string is split into a sort name per author
//     where the two line up.
//   - Whitespace in a one-line value, such as a title, is collapsed. The 9P
//     authors file holds one author per line.
//   - A repeated author, subject or contributor is read once, as the index
//     keys each on (book, entry).
package pdf

import (
	"strings"

	"github.com/ramblingenzyme/ebookfs/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	pdffile "github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

func Parse(path string) (*book.Bib, error) {
	b, err := pdffile.Open(path)
	if err != nil {
		return nil, err
	}
	defer b.Close()

	return bib(b)
}

func bib(b *pdffile.Book) (*book.Bib, error) {
	bib := &book.Bib{
		Title:       line(b.Title),
		SortTitle:   line(b.SortTitle),
		Authors:     authors(b.Authors, b.AuthorSort),
		Series:      (*formats.Series)(b.Series).Ref(),
		Description: b.Description,
		Language:    b.Language,
		Publisher:   line(b.Publisher),
		Rights:      b.Rights,
		Pubdate:     b.Pubdate(),
		Subjects:    lines(b.Subjects),
		Identifiers: b.Identifiers(),
	}
	for _, name := range lines(b.Contributors) {
		bib.Contributors = append(bib.Contributors, book.Contributor{Name: name})
	}

	if bib.Title == "" {
		return bib, formats.ErrNoTitle
	}

	return bib, nil
}

func line(s string) string { return strings.Join(strings.Fields(s), " ") }

func lines(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = line(x)
	}

	return book.FirstOf(out, func(s string) string { return s })
}

// calibreAuthorSep joins the sort names in calibre:author_sort.
const calibreAuthorSep = " & "

// authors pairs names with the sort names in authorSort. A sort name equal to
// its author's name is dropped, since joinSortNames writes that for an author
// with none.
func authors(names []string, authorSort string) []book.Author {
	if len(names) == 0 {
		return []book.Author{{Name: book.UnknownAuthor}}
	}

	sorts := splitSortNames(authorSort, len(names))
	out := make([]book.Author, len(names))

	for i, name := range names {
		out[i].Name = line(name)
		if sorts != nil && line(sorts[i]) != out[i].Name {
			out[i].SortName = line(sorts[i])
		}
	}

	return book.FirstOf(out, func(a book.Author) string { return a.Name })
}

// splitSortNames returns n sort names, or nil when authorSort does not hold
// exactly that many.
func splitSortNames(authorSort string, n int) []string {
	if n == 1 {
		return []string{authorSort}
	}

	if parts := strings.Split(authorSort, calibreAuthorSep); len(parts) == n {
		return parts
	}

	return nil
}
