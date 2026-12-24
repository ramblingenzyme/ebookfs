package cbz_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/cbztest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	cbzfile "github.com/ramblingenzyme/ebookfs/pkg/cbz"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/cbz"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

var format = cbz.NewFormat()

func write(t *testing.T, info string, extra ...string) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), "c.cbz")
	epubtest.Write(t, p, cbztest.Bytes(t, info, extra...))

	return p
}

func held(t *testing.T, p string) cbzfile.Metadata {
	t.Helper()

	f, err := cbzfile.Open(p)
	epubtest.Must(t, err)

	defer f.Close()

	return f.Metadata
}

func volume(v ...string) *map[string][]string { return &map[string][]string{"volume": v} }

func TestEveryEditIsReadBack(t *testing.T) {
	p := write(t, "<Title>Before</Title><Year>2012</Year><Month>3</Month>")

	e := book.Edits{
		Title: new("T"), Description: new("D"), Language: new("fr"), Publisher: new("P"),
		Authors: &[]book.Author{{Name: "Ann B"}, {Name: "Cy D"}},
		Series:  new("S"), SeriesIndex: new("1A"), Subjects: &[]string{"y", "x"}, Fields: volume("2"),
	}
	want := &book.Bib{
		Title: "T", Description: "D", Language: "fr", Publisher: "P",
		Authors: *e.Authors, Series: &book.SeriesRef{Name: "S", Index: "1A"}, Subjects: *e.Subjects, Fields: *e.Fields,
		Pubdate: "2012-03", CoverPath: "1.jpg", CoverSize: int64(len(cbztest.Page)),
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
}

func TestUntitledComicIsTitledByIssue(t *testing.T) {
	p := write(t, "<Series>Saga</Series><Number>12</Number>")

	for _, step := range []struct {
		e          book.Edits
		read, held string
	}{
		{book.Edits{Publisher: new("P")}, "Saga #12", ""},
		{book.Edits{Title: new("Saga #12")}, "Saga #12", ""},
		{book.Edits{SeriesIndex: new("13")}, "Saga #13", ""},
		{book.Edits{Title: new("The Will")}, "The Will", "The Will"},
	} {
		b, err := format.Rewrite(p, step.e)
		epubtest.Must(t, err)

		if got := held(t, p).Title; b.Title != step.read || got != step.held {
			t.Errorf("title read as %q, held as %q; want %q, %q", b.Title, got, step.read, step.held)
		}
	}
}

func TestComicWithNothingToTitleIt(t *testing.T) {
	for _, info := range []string{"", "<Series>Saga</Series>", "<Number>1</Number>"} {
		if _, err := format.Parse(write(t, info)); !errors.Is(err, formats.ErrNoTitle) {
			t.Errorf("%q: got %v", info, err)
		}
	}

	p := write(t, "<Series>Saga</Series><Number>1</Number>")
	if _, err := format.Rewrite(p, book.Edits{Series: new("")}); !errors.Is(err, formats.ErrNoTitle) {
		t.Errorf("clearing the series: got %v", err)
	}

	if got := held(t, p).Series; got != "Saga" {
		t.Errorf("a refused edit left series %q", got)
	}
}

// An edit elsewhere must not lose what the library reads as none.
func TestUnusableValuesAreReadAsNoneButKept(t *testing.T) {
	long := strings.Repeat("9", 65)

	for _, info := range []string{
		"<Title>T</Title><Number>7</Number><Volume>two</Volume>",
		"<Title>T</Title><Series>S</Series><Number>" + long + "</Number>",
	} {
		p := write(t, info)
		before := held(t, p)

		b, err := format.Rewrite(p, book.Edits{Publisher: new("P")})
		epubtest.Must(t, err)

		if b.Fields != nil || b.Series != nil && b.Series.Index != "" {
			t.Errorf("read as series %+v, fields %v", b.Series, b.Fields)
		}

		before.Publisher = "P"
		if got := held(t, p); !reflect.DeepEqual(got, before) {
			t.Errorf("held %+v, want %+v", got, before)
		}
	}
}

func TestCheckRefusals(t *testing.T) {
	for name, e := range map[string]book.Edits{
		"comma in author":   {Authors: &[]book.Author{{Name: "Vaughan, Brian"}}},
		"comma in subject":  {Subjects: &[]string{"a,b"}},
		"worded volume":     {Fields: volume("two")},
		"two volumes":       {Fields: volume("1", "2")},
		"long issue number": {Series: new("S"), SeriesIndex: new(strings.Repeat("9", 65))},
		"cover":             {Cover: &[]byte{1}},
	} {
		if formats.Validate(format, e, &book.Book{Bib: book.Bib{CoverPath: "1.jpg"}}) == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	if v := formats.Validate(format, book.Edits{Fields: volume()}, &book.Book{}); v != nil {
		t.Errorf("clearing the volume: %v", v)
	}
}

func TestFiling(t *testing.T) {
	filing := func(tail string) formats.Filing { return formats.Filing{Group: "Saga", Name: "Saga", Tail: tail} }

	for _, tc := range []struct {
		number string
		volume *map[string][]string
		want   formats.Filing
	}{
		{"1", volume("2"), filing("v02 #001")},
		{"1", volume("2012"), filing("v2012 #001")},
		{"012", nil, filing("#012")},
		{"1000", nil, filing("#1000")},
		{"1A", nil, filing("#001A")},
		{"0.5", nil, filing("#000.5")},
		{"-1", nil, filing("#-001")},
		{"Annual 1", nil, filing("#Annual 1")},
		{"", volume("2"), formats.Filing{Group: "W", Name: "T", Credit: "W"}},
	} {
		b := book.Edits{Fields: tc.volume}.Apply(book.Bib{
			Title: "T", Authors: []book.Author{{Name: "W"}}, Series: &book.SeriesRef{Name: "Saga", Index: tc.number},
		})
		if got := format.Filing(&b); got != tc.want {
			t.Errorf("%q: got %+v, want %+v", tc.number, got, tc.want)
		}
	}
}

func TestIdentity(t *testing.T) {
	issue := func(title, writer, series, number string, volume ...string) *book.Bib {
		return &book.Bib{
			Title: title, Authors: []book.Author{{Name: writer}}, Series: &book.SeriesRef{Name: series, Index: number},
			Fields: map[string][]string{"volume": volume},
		}
	}
	first := issue("T", "W", "Saga", "1", "2")

	for name, tc := range map[string]struct {
		b    *book.Bib
		same bool
	}{
		"other title and writer": {issue("U", "X", "Saga", "1", "2"), true},
		"padded numbers":         {issue("T", "W", "Saga", "001", "02"), true},
		"another number":         {issue("T", "W", "Saga", "2", "2"), false},
		"another volume":         {issue("T", "W", "Saga", "1", "3"), false},
		"no volume":              {issue("T", "W", "Saga", "1"), false},
		"another series":         {issue("T", "W", "Sagas", "1", "2"), false},
		"no number":              {issue("T", "W", "Saga", ""), false},
	} {
		if got := format.Identity(tc.b) == format.Identity(first); got != tc.same {
			t.Errorf("%s: duplicate = %v", name, got)
		}
	}

	// ADR-0041: without a number, a comic is compared as an epub is.
	if b := issue("T", "W", "Saga", ""); format.Identity(b) != formats.IdentityByAuthor(b) {
		t.Errorf("no number: got %s", format.Identity(b))
	}
}

func TestDetect(t *testing.T) {
	notZip := filepath.Join(t.TempDir(), "x")
	epubtest.Write(t, notZip, []byte("%PDF-1.7"))

	for name, tc := range map[string]struct {
		path string
		want bool
	}{
		"tagged":      {write(t, "<Title>T</Title>"), true},
		"untagged":    {write(t, ""), true},
		"word file":   {write(t, "", "[Content_Types].xml"), false},
		"broken epub": {write(t, "", "META-INF/container.xml"), false},
		"not a zip":   {notZip, false},
	} {
		if got, err := format.Detect(tc.path); got != tc.want || err != nil {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
}

func TestOpenReadsTheFirstPage(t *testing.T) {
	r, err := format.Open(write(t, ""), "")
	epubtest.Must(t, err)

	defer r.Close()

	if cover, err := r.Cover(); string(cover) != cbztest.Page || err != nil {
		t.Errorf("got %q, %v", cover, err)
	}
}
