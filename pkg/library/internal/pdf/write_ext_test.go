package pdf_test

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/pdf"
)

func TestRewriteEveryField(t *testing.T) {
	path := build(t, map[string]string{"Title": "(Old)"}, "")

	got := rewrite(t, path, book.Edits{
		Title:        new("New"),
		SortTitle:    new("New, The"),
		Description:  new("About"),
		Language:     new("en"),
		Publisher:    new("A Press"),
		Rights:       new("CC0"),
		Authors:      &[]book.Author{{Name: "Jane Doe"}, {Name: "Rick Roe", SortName: "Roe, Rick"}},
		Series:       new("The Saga"),
		SeriesIndex:  new("2.1"),
		Subjects:     &[]string{"Fiction"},
		Contributors: &[]book.Contributor{{Name: "Ed Editor"}},
	})

	assertBib(t, got, &book.Bib{
		Title:        "New",
		SortTitle:    "New, The",
		Description:  "About",
		Language:     "en",
		Publisher:    "A Press",
		Rights:       "CC0",
		Authors:      []book.Author{{Name: "Jane Doe"}, {Name: "Rick Roe", SortName: "Roe, Rick"}},
		Series:       &book.SeriesRef{Name: "The Saga", Index: "2.1"},
		Subjects:     []string{"Fiction"},
		Contributors: []book.Contributor{{Name: "Ed Editor"}},
		Identifiers:  map[string]string{},
	})
}

func TestRewriteKeepsTheOtherHalfOfASeries(t *testing.T) {
	path := build(t, nil, everyProperty)

	if got := rewrite(t, path, book.Edits{SeriesIndex: new("3")}).Series; got.Name != "The Saga" || got.Index != "3" {
		t.Errorf("series = %+v, want The Saga at 3", got)
	}

	if got := rewrite(t, path, book.Edits{Series: new("Other")}).Series; got.Name != "Other" || got.Index != "3" {
		t.Errorf("series = %+v, want Other at 3", got)
	}

	if got := rewrite(t, path, book.Edits{Series: new("")}).Series; got != nil {
		t.Errorf("series = %+v, want none", got)
	}
}

func TestRewriteASeriesWithNoIndex(t *testing.T) {
	path := build(t, map[string]string{"Title": "(T)"}, "")

	if got := rewrite(t, path, book.Edits{Series: new("The Saga")}).Series; got == nil || got.Index != "1" {
		t.Errorf("series = %+v, want The Saga at 1", got)
	}
}

// Both describe the value the edit replaced.
func TestRewriteDropsStaleSortNames(t *testing.T) {
	got := rewrite(t, build(t, nil, everyProperty), book.Edits{
		Title:   new("Other"),
		Authors: &[]book.Author{{Name: "Ann Author"}, {Name: "Bo Writer"}},
	})

	if got.SortTitle != "" {
		t.Errorf("sort title = %q, want none", got.SortTitle)
	}

	if want := []book.Author{{Name: "Ann Author"}, {Name: "Bo Writer"}}; !reflect.DeepEqual(got.Authors, want) {
		t.Errorf("authors = %+v, want %+v", got.Authors, want)
	}
}

func TestRewriteRefusesWhatAPDFCannotHold(t *testing.T) {
	for name, e := range map[string]book.Edits{
		"contributors": {Contributors: &[]book.Contributor{{Name: "Ed", Role: "edt"}}},
		"authors":      {Authors: &[]book.Author{{Name: "A", SortName: "B & C"}, {Name: "D"}}},
		"cover":        {Cover: new([]byte("jpeg"))},
		"title":        {Title: new(" ")},
	} {
		t.Run(name, func(t *testing.T) {
			path := build(t, nil, everyProperty)

			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			_, err = pdf.Rewrite(path, &book.Book{Bib: *parse(t, path)}, e)

			var ve *book.ValidationError
			if !errors.As(err, &ve) || (*ve)[0].Field != name {
				t.Errorf("err = %v, want a ValidationError on %s", err, name)
			}

			if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
				t.Error("a refused edit rewrote the file")
			}
		})
	}
}
