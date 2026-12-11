package pdf

import (
	"fmt"
	"strings"

	"github.com/ramblingenzyme/ebookfs/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	pdffile "github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

// Rewrite applies e to the PDF at path and returns the book's metadata as read
// back from the file. If e names no field the file holds, it returns b.Bib
// without opening the file. Every check runs before anything is written.
func Rewrite(path string, b *book.Book, e book.Edits) (*book.Bib, error) {
	if !e.HasCoverEdit() && !e.HasBibEdits() {
		// A hook can blank the title ingest supplied, which is then no edit.
		if b.Title == "" {
			return nil, formats.ErrNoTitle
		}

		return &b.Bib, nil
	}

	// Library.Edit validates e too. This catches a caller that skipped it, and
	// refuses a cover, since no PDF has one to replace.
	if v := book.Validate(e, b); v != nil {
		return nil, v
	}

	f, err := pdffile.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if err := apply(f, e); err != nil {
		return nil, err
	}

	// Checked before Save, as a file left without a title drops out of the
	// library at the next reindex.
	if _, err := bib(f); err != nil {
		return nil, err
	}

	if err := f.Save(); err != nil {
		return nil, err
	}

	return bib(f)
}

func apply(f *pdffile.Book, e book.Edits) error {
	formats.Fields{
		Title:       &f.Title,
		SortTitle:   &f.SortTitle,
		Description: &f.Description,
		Language:    &f.Language,
		Publisher:   &f.Publisher,
		Rights:      &f.Rights,
		Subjects:    &f.Subjects,
	}.Apply(e)

	if e.Series != nil || e.SeriesIndex != nil {
		f.Series = (*pdffile.Series)((*formats.Series)(f.Series).Edit(e))
	}

	if e.Authors != nil {
		sorts, err := joinSortNames(*e.Authors)
		if err != nil {
			return err
		}

		f.Authors, f.AuthorSort = names(*e.Authors), sorts
	}

	if e.Contributors != nil {
		f.Contributors = nil

		for _, c := range *e.Contributors {
			if c.Role != "" {
				return refuse("contributors", fmt.Sprintf("%q has the role %s, and a PDF cannot hold roles", c.Name, c.Role))
			}

			f.Contributors = append(f.Contributors, c.Name)
		}
	}

	return nil
}

func names(as []book.Author) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.Name
	}

	return out
}

// joinSortNames is the inverse of splitSortNames. An author with no sort name
// is joined by name, which keeps the rest in step.
func joinSortNames(as []book.Author) (string, error) {
	sorts := make([]string, len(as))
	stated := false

	for i, a := range as {
		sorts[i] = a.SortName
		if a.SortName == "" {
			sorts[i] = a.Name
		}

		stated = stated || a.SortName != ""
	}

	if !stated {
		return "", nil
	}

	joined := strings.Join(sorts, calibreAuthorSep)
	if splitSortNames(joined, len(as)) == nil {
		return "", refuse("authors", fmt.Sprintf("a PDF cannot hold sort names for several authors when one contains %q", calibreAuthorSep))
	}

	return joined, nil
}

func refuse(field, message string) error {
	return &book.ValidationError{{Field: field, Message: message}}
}
