package pdf_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/pdftest"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/pdf"
	pdffile "github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

var format = pdf.NewFormat()

func write(t *testing.T, m pdffile.Metadata) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), "b.pdf")
	epubtest.Write(t, p, pdftest.Bytes(t, m))

	return p
}

func metadata(t *testing.T, p string) pdffile.Metadata {
	t.Helper()

	f, err := pdffile.Open(p)
	epubtest.Must(t, err)

	defer f.Close()

	return f.Metadata
}

func TestEveryEditIsReadBack(t *testing.T) {
	p := write(t, pdffile.Metadata{Title: "Before", Keywords: "kept"})

	e := book.Edits{
		Title: new("T"), SortTitle: new("ST"), Description: new("D"), Language: new("fr"), Publisher: new("P"), Rights: new("R"),
		Authors: &[]book.Author{{Name: "Ann B", SortName: "B, Ann"}, {Name: "Cy D"}},
		Series:  new("S"), SeriesIndex: new("2.5"), Subjects: &[]string{"y", "x"}, Contributors: &[]book.Contributor{{Name: "C"}},
	}
	want := &book.Bib{
		Title: "T", SortTitle: "ST", Description: "D", Language: "fr", Publisher: "P", Rights: "R",
		Authors: *e.Authors, Series: &book.SeriesRef{Name: "S", Index: "2.5"}, Subjects: *e.Subjects, Contributors: *e.Contributors,
		Pubdate: pdftest.Pubdate, Identifiers: map[string]string{"isbn": pdftest.ISBN},
	}

	if v := formats.Validate(format, e, &book.Book{}); v != nil {
		t.Fatal(v)
	}

	rewritten, err := format.Rewrite(p, e)
	epubtest.Must(t, err)

	parsed, err := format.Parse(p)
	epubtest.Must(t, err)

	for stage, got := range map[string]*book.Bib{"rewritten": rewritten, "parsed": parsed} {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", stage, got, want)
		}
	}

	if got := metadata(t, p).Keywords; got != "kept" {
		t.Errorf("keywords = %q", got)
	}
}

func TestTitleAndSeriesRules(t *testing.T) {
	p := write(t, pdffile.Metadata{Title: "The T", SortTitle: "T, The", Series: &pdffile.Series{Name: "S", Index: "2.2.1"}})

	b, err := format.Parse(p)
	epubtest.Must(t, err)

	if len(b.Authors) != 0 || b.Series.Index != "1" {
		t.Errorf("authors %v, series %+v; want none, and position 1", b.Authors, b.Series)
	}

	for _, step := range []struct {
		e      book.Edits
		sort   string
		series *pdffile.Series
	}{
		{book.Edits{Title: new("The T")}, "T, The", &pdffile.Series{Name: "S", Index: "2.2.1"}},
		{book.Edits{Title: new("New"), SeriesIndex: new("3")}, "", &pdffile.Series{Name: "S", Index: "3"}},
		{book.Edits{Series: new("Other")}, "", &pdffile.Series{Name: "Other", Index: "3"}},
		{book.Edits{Series: new("")}, "", nil},
		{book.Edits{SeriesIndex: new("4")}, "", nil},
	} {
		_, err := format.Rewrite(p, step.e)
		epubtest.Must(t, err)

		if m := metadata(t, p); m.SortTitle != step.sort || !reflect.DeepEqual(m.Series, step.series) {
			t.Errorf("sort title %q, series %+v; want %q, %+v", m.SortTitle, m.Series, step.sort, step.series)
		}
	}
}

func TestUntitledPDFIsRefused(t *testing.T) {
	p := write(t, pdffile.Metadata{Authors: []string{"A"}})

	if _, err := format.Parse(p); err == nil {
		t.Error("Parse accepted a PDF with no title")
	}

	before, err := os.ReadFile(p)
	epubtest.Must(t, err)

	if _, err := format.Rewrite(p, book.Edits{Rights: new("R")}); err == nil {
		t.Error("Rewrite accepted a PDF with no title")
	}

	if after, err := os.ReadFile(p); err != nil || !slices.Equal(before, after) {
		t.Error("a refused edit changed the file")
	}
}

func TestFiling(t *testing.T) {
	for _, tc := range []struct {
		authors []book.Author
		want    formats.Filing
	}{
		{[]book.Author{{Name: "A"}, {Name: "B"}}, formats.Filing{Group: "A & B", Name: "T", Credit: "A & B"}},
		{nil, formats.Filing{Group: "Unknown", Name: "T"}},
	} {
		if got := format.Filing(&book.Bib{Title: "T", Authors: tc.authors}); got != tc.want {
			t.Errorf("Filing = %+v, want %+v", got, tc.want)
		}
	}
}

func TestAuthorSortIsSplit(t *testing.T) {
	for name, tc := range map[string]struct {
		authors []string
		sort    string
		want    []string
	}{
		"one author takes it whole": {[]string{"Simon & Schuster"}, "Schuster & Simon", []string{"Schuster & Simon"}},
		"in author order":           {[]string{"Ann B", "Cy D"}, "B, Ann & D, Cy", []string{"B, Ann", "D, Cy"}},
		"too few parts":             {[]string{"Ann B", "Cy D"}, "B, Ann", []string{"", ""}},
		"too many parts":            {[]string{"Ann B", "Cy D"}, "B & C & D", []string{"", ""}},
		"the author's own name":     {[]string{"Ann B", "Cher"}, "B, Ann & Cher", []string{"B, Ann", ""}},
		"none":                      {[]string{"Ann B", "Cy D"}, "", []string{"", ""}},
	} {
		t.Run(name, func(t *testing.T) {
			p := write(t, pdffile.Metadata{Title: "T", Authors: tc.authors, AuthorSort: tc.sort})

			b, err := format.Parse(p)
			epubtest.Must(t, err)

			var got []string
			for _, a := range b.Authors {
				got = append(got, a.SortName)
			}

			if !slices.Equal(got, tc.want) {
				t.Errorf("sort names = %q, want %q", got, tc.want)
			}

			// Saving the authors as they were read keeps a string that did not split.
			_, err = format.Rewrite(p, book.Edits{Authors: &b.Authors, Rights: new("R")})
			epubtest.Must(t, err)

			if m := metadata(t, p); m.AuthorSort != tc.sort || m.Rights != "R" {
				t.Errorf("author sort = %q, want %q kept", m.AuthorSort, tc.sort)
			}

			// Changed authors with no sort names leave none behind.
			_, err = format.Rewrite(p, book.Edits{Authors: &[]book.Author{{Name: "New"}}})
			epubtest.Must(t, err)

			if m := metadata(t, p); m.AuthorSort != "" {
				t.Errorf("author sort = %q after the authors changed", m.AuthorSort)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		e    book.Edits
		want string // the field at fault
	}{
		"no language":                                {book.Edits{Language: new("")}, ""},
		"decimal position":                           {book.Edits{SeriesIndex: new("2.00")}, ""},
		"multi-level position":                       {book.Edits{SeriesIndex: new("2.2.1")}, "series_index"},
		"separator, one author":                      {book.Edits{Authors: &[]book.Author{{Name: "S", SortName: "A & B"}}}, ""},
		"separator in names, none sorted":            {book.Edits{Authors: &[]book.Author{{Name: "A & B"}, {Name: "C"}}}, ""},
		"separator in a sort name":                   {book.Edits{Authors: &[]book.Author{{Name: "S", SortName: "A & B"}, {Name: "C"}}}, "author_sort"},
		"separator in a name written as a sort name": {book.Edits{Authors: &[]book.Author{{Name: "A & B"}, {Name: "C D", SortName: "D, C"}}}, "author_sort"},
		"sort name equal to the name":                {book.Edits{Authors: &[]book.Author{{Name: "Cher", SortName: "Cher"}, {Name: "B"}}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := ""
			if faults := format.Check(tc.e); len(faults) > 0 {
				got = faults[0].Field
			}

			if got != tc.want {
				t.Errorf("fault on %q, want %q", got, tc.want)
			}
		})
	}
}

// A broken PDF is still a PDF, so that Parse can name its fault.
func TestDetect(t *testing.T) {
	whole := pdftest.Bytes(t, pdffile.Metadata{Title: "T"})

	for name, tc := range map[string]struct {
		data []byte
		want bool
	}{
		"pdf":                 {whole, true},
		"after junk":          {append(make([]byte, 1019), whole...), true},
		"after too much junk": {append(make([]byte, 1020), whole...), false},
		"truncated":           {whole[:20], true},
		"epub":                {epubtest.Bytes(epubtest.Simple("T", "A"), nil), false},
		"empty":               {nil, false},
	} {
		p := filepath.Join(t.TempDir(), "f")
		epubtest.Write(t, p, tc.data)

		if got, err := format.Detect(p); got != tc.want || err != nil {
			t.Errorf("%s: Detect = %v, %v", name, got, err)
		}
	}

	if _, err := format.Detect(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
}

func TestReader(t *testing.T) {
	r, err := format.Open(write(t, pdffile.Metadata{Title: "T"}), "")
	epubtest.Must(t, err)

	head := make([]byte, 5)
	if _, err := r.ReadAt(head, 0); err != nil || string(head) != "%PDF-" {
		t.Errorf("ReadAt = %q, %v", head, err)
	}

	if _, err := r.Cover(); !errors.Is(err, formats.ErrNoCover) {
		t.Errorf("Cover: %v", err)
	}

	epubtest.Must(t, r.Close())

	_, readErr := r.ReadAt(head, 0)
	_, coverErr := r.Cover()

	for _, err := range []error{readErr, coverErr, r.Close()} {
		if !errors.Is(err, formats.ErrClosed) {
			t.Errorf("after Close: %v", err)
		}
	}
}
