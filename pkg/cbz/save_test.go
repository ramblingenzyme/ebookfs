package cbz_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/pkg/cbz"
)

var full = cbz.Metadata{
	Title: "The Will & Way", Series: "Saga", Number: "1A", Volume: "2012",
	Writers:   []string{"Brian K. Vaughan", "Fiona Staples"},
	Summary:   "First line.\n\nSecond line.",
	Publisher: "Image",
	Genres:    []string{"Science Fiction", "Fantasy"},
	Language:  "en",
	Date:      cbz.Date{Year: 2012, Month: 2, Day: 29},
}

// saveInfo saves change to a comic whose ComicInfo.xml is info and returns the
// new ComicInfo.xml.
func saveInfo(t *testing.T, info string, change func(*cbz.Book)) string {
	t.Helper()

	b := open(t, entry{"1.jpg", "one"}, entry{"ComicInfo.xml", info})
	change(b)
	must(t, b.Save())

	data, err := b.ReadEntry("ComicInfo.xml")
	must(t, err)

	return string(data)
}

func TestSaveRoundTrip(t *testing.T) {
	for name, entries := range map[string][]entry{
		"existing ComicInfo.xml": {{"a/1.jpg", "one"}, {"a/comicinfo.xml", "<ComicInfo><writer>Old</writer></ComicInfo>"}},
		"no ComicInfo.xml":       {{"a/1.jpg", "one"}},
	} {
		p := write(t, entries...)
		b, err := cbz.Open(p)
		must(t, err)

		b.Metadata = full
		must(t, b.Save())

		// The same handle saves again, then reads the renamed file.
		b.Title = "Second"
		must(t, b.Save())
		must(t, b.Close())

		b, err = cbz.Open(p)
		must(t, err)

		want := full
		want.Title = "Second"

		if !reflect.DeepEqual(b.Metadata, want) {
			t.Errorf("%s: got  %+v\nwant %+v", name, b.Metadata, want)
		}

		b.Metadata = cbz.Metadata{}
		must(t, b.Save())

		if !reflect.DeepEqual(b.Metadata, cbz.Metadata{}) {
			t.Errorf("%s: cleared, got %+v", name, b.Metadata)
		}

		b.Close()
	}
}

func TestSaveCreatesComicInfoInSchemaOrder(t *testing.T) {
	b := open(t, entry{"a/1.jpg", "one"})
	b.Writers, b.Title, b.Number = []string{"W"}, "T", "1"
	must(t, b.Save())

	got, err := b.ReadEntry("ComicInfo.xml")
	must(t, err)

	want := `<?xml version="1.0" encoding="utf-8"?>
<ComicInfo>
  <Title>T</Title>
  <Number>1</Number>
  <Writer>W</Writer>
</ComicInfo>
`
	if string(got) != want {
		t.Errorf("got %s", got)
	}
}

func TestSaveChangesOnlyTheEditedElements(t *testing.T) {
	const info = `<?xml version="1.0"?>
<ComicInfo xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <Series>Old</Series>
  <Volume>v2</Volume>
  <Year>MMXII</Year>
  <!-- kept -->
  <writer>A,B,A</writer>
  <Penciller>P</Penciller>
  <Custom>x</Custom>
  <Pages>
    <Page Image="0" Type="FrontCover"/>
  </Pages>
</ComicInfo>`

	got := saveInfo(t, info, func(b *cbz.Book) { b.Series, b.Number = "New", "3" })
	want := strings.Replace(info, "<Series>Old</Series>", "<Series>New</Series>\n  <Number>3</Number>", 1)

	if got != want {
		t.Errorf("got %s", got)
	}
}

func TestSaveLeavesOneOfARepeatedElement(t *testing.T) {
	got := saveInfo(t, "<ComicInfo><Title>A<!-- c --><b/>B</Title><title>C</title></ComicInfo>",
		func(b *cbz.Book) { b.Title = "New" })

	if got != "<ComicInfo><Title>New</Title></ComicInfo>" {
		t.Errorf("got %s", got)
	}
}

func TestSaveCopiesTheRestOfTheArchive(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.cbz")

	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)
	must(t, zw.SetComment("scanned by x"))

	for _, h := range []*zip.FileHeader{
		{Name: "a/"}, {Name: "a/2.jpg", Method: zip.Store}, {Name: "ComicInfo.xml", Method: zip.Deflate}, {Name: "a/1.jpg", Method: zip.Deflate},
	} {
		w, err := zw.CreateHeader(h)
		must(t, err)

		if h.Name == "ComicInfo.xml" {
			_, err = io.WriteString(w, "<ComicInfo/>")
		} else if h.Name != "a/" {
			_, err = io.WriteString(w, strings.Repeat(h.Name, 100))
		}

		must(t, err)
	}

	must(t, zw.Close())
	must(t, os.WriteFile(p, buf.Bytes(), 0o640))

	b, err := cbz.Open(p)
	must(t, err)

	b.Title = "T"
	must(t, b.Save())
	must(t, b.Close())

	before, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	must(t, err)
	after, err := zip.OpenReader(p)
	must(t, err)

	defer after.Close()

	if after.Comment != "scanned by x" || len(after.File) != len(before.File) {
		t.Fatalf("comment %q, %d entries", after.Comment, len(after.File))
	}

	for i, f := range before.File {
		g := after.File[i]
		if g.Name != f.Name || g.Method != f.Method || f.Name != "ComicInfo.xml" && !bytes.Equal(raw(t, f), raw(t, g)) {
			t.Errorf("entry %d: %s became %s, or its bytes changed", i, f.Name, g.Name)
		}
	}

	fi, err := os.Stat(p)
	must(t, err)

	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func raw(t *testing.T, f *zip.File) []byte {
	t.Helper()

	r, err := f.OpenRaw()
	must(t, err)
	data, err := io.ReadAll(r)
	must(t, err)

	return data
}

func TestSaveRefusesValuesTheFormatCannotHold(t *testing.T) {
	for name, change := range map[string]func(*cbz.Book){
		"comma in writer":     func(b *cbz.Book) { b.Writers = []string{"Vaughan, Brian"} },
		"comma in genre":      func(b *cbz.Book) { b.Genres = []string{"a,b"} },
		"volume not a number": func(b *cbz.Book) { b.Volume = "two" },
		"control character":   func(b *cbz.Book) { b.Title = "a\x01" },
		"month without year":  func(b *cbz.Book) { b.Date.Month = 3 },
		"day without month":   func(b *cbz.Book) { b.Date = cbz.Date{Year: 2012, Day: 3} },
		"30 February":         func(b *cbz.Book) { b.Date = cbz.Date{Year: 2012, Month: 2, Day: 30} },
		"month 13":            func(b *cbz.Book) { b.Date = cbz.Date{Year: 2012, Month: 13} },
		"negative day":        func(b *cbz.Book) { b.Date = cbz.Date{Year: 2012, Month: 2, Day: -1} },
		"five-digit year":     func(b *cbz.Book) { b.Date.Year = 20120 },
		"negative year":       func(b *cbz.Book) { b.Date.Year = -1 },
	} {
		b := openInfo(t, "")
		change(b)

		if err := b.Save(); !errors.Is(err, cbz.ErrInvalidValue) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestSaveWritesARepeatOnce(t *testing.T) {
	b := openInfo(t, "")
	b.Writers = []string{"A", "B", "A"}
	must(t, b.Save())

	if !slices.Equal(b.Writers, []string{"A", "B"}) {
		t.Errorf("got %q", b.Writers)
	}
}

func TestUnchangedSaveLeavesTheFileAlone(t *testing.T) {
	p := write(t, entry{"1.jpg", "one"})
	b, err := cbz.Open(p)
	must(t, err)

	defer b.Close()

	before, err := os.Stat(p)
	must(t, err)
	must(t, b.Save())

	after, err := os.Stat(p)
	must(t, err)

	if !os.SameFile(before, after) {
		t.Error("the file was replaced")
	}
}

func TestFailedSaveLeavesTheOriginal(t *testing.T) {
	p := write(t, entry{"1.jpg", "one"})
	b, err := cbz.Open(p)
	must(t, err)

	defer b.Close()

	before, err := os.ReadFile(p)
	must(t, err)

	atomicfs.Fault = func() error { return errors.New("disk") }
	defer func() { atomicfs.Fault = nil }()

	b.Title = "T"
	if err := b.Save(); err == nil {
		t.Fatal("saved")
	}

	after, err := os.ReadFile(p)
	must(t, err)

	names, err := os.ReadDir(filepath.Dir(p))
	must(t, err)

	if !bytes.Equal(before, after) || len(names) != 1 {
		t.Errorf("the original changed, or a temporary file is left: %v", names)
	}

	if _, err := b.Cover(); err != nil {
		t.Errorf("the book is unusable after a failed save: %v", err)
	}
}

func TestSaveAfterClose(t *testing.T) {
	b := openInfo(t, "")
	b.Close()

	if err := b.Save(); !errors.Is(err, cbz.ErrClosed) {
		t.Errorf("got %v", err)
	}
}
