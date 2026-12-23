package formats_test

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

type base = formats.Format

// comic writes covers, contributors without their roles, and a volume of its
// own, and holds no comma in an author's name.
type comic struct{ base }

func (comic) Format() book.Format { return "cbz" }

func (comic) OptionalFields() []book.Field {
	return []book.Field{book.FieldCover, book.FieldContributors, "volume"}
}

func (comic) Check(e book.Edits) []book.FieldError {
	if e.Authors != nil && (*e.Authors)[0].Name == "Last, First" {
		return []book.FieldError{{Field: "authors", Message: "comma"}}
	}

	return nil
}

func TestValidate(t *testing.T) {
	b := &book.Book{Bib: book.Bib{CoverPath: "1.png"}}

	for name, tc := range map[string]struct {
		e    book.Edits
		want string
	}{
		"core fields":           {book.Edits{Title: new("T"), Authors: &[]book.Author{{Name: "A"}}}, ""},
		"declared fields":       {book.Edits{Cover: &[]byte{1}, Contributors: &[]book.Contributor{{Name: "C"}}}, ""},
		"sidecar fields":        {book.Edits{Tags: &[]string{"x"}}, ""},
		"clearing the language": {book.Edits{Language: new("")}, ""},
		"blank language": {
			book.Edits{Language: new(" ")},
			`language: language " " is not a recognised BCP 47 / ISO 639 code`,
		},
		"clearing undeclared fields": {book.Edits{SortTitle: new(""), Rights: new("")}, ""},
		"own field":                  {book.Edits{Fields: &map[string][]string{"volume": {"2"}}}, ""},
		"clearing a misspelled own field": {
			book.Edits{Fields: &map[string][]string{"volumne": {}}},
			"volumne: cannot be written to cbz files",
		},
		"undeclared fields": {
			book.Edits{SortTitle: new("T"), Rights: new("CC")},
			"sort_title: cannot be written to cbz files; rights: cannot be written to cbz files",
		},
		"undeclared part of an author": {
			book.Edits{Authors: &[]book.Author{{Name: "A", SortName: "a"}}},
			"author_sort: cannot be written to cbz files",
		},
		"undeclared part of a contributor": {
			book.Edits{Contributors: &[]book.Contributor{{Name: "C", Role: "edt"}}},
			"contributor_role: cannot be written to cbz files",
		},
		"every kind of fault at once": {
			book.Edits{Title: new(""), Rights: new("CC"), Authors: &[]book.Author{{Name: "Last, First"}}},
			"title: title must not be empty; rights: cannot be written to cbz files; authors: comma",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := ""
			if v := formats.Validate(comic{}, tc.e, b); v != nil {
				got = v.Error()
			}

			if got != tc.want {
				t.Errorf("Validate = %q, want %q", got, tc.want)
			}
		})
	}
}
