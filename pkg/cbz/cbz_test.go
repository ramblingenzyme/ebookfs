package cbz_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/cbz"
)

func TestReadsMetadata(t *testing.T) {
	b := openInfo(t, `
  <Title>The Will</Title>
  <Series>Saga</Series>
  <Number>1A</Number>
  <Volume>2012</Volume>
  <Summary>
First line.

Second line.
  </Summary>
  <Year>2012</Year><Month>3</Month><Day>14</Day>
  <Writer>Brian K. Vaughan, Fiona Staples</Writer>
  <Publisher>Image</Publisher>
  <Genre>Science Fiction,Fantasy</Genre>
  <LanguageISO>en</LanguageISO>`)

	want := cbz.Metadata{
		Title: "The Will", Series: "Saga", Number: "1A", Volume: "2012",
		Writers:   []string{"Brian K. Vaughan", "Fiona Staples"},
		Summary:   "First line.\n\nSecond line.",
		Publisher: "Image",
		Genres:    []string{"Science Fiction", "Fantasy"},
		Language:  "en",
		Date:      cbz.Date{Year: 2012, Month: 3, Day: 14},
	}
	if !reflect.DeepEqual(b.Metadata, want) {
		t.Errorf("got  %+v\nwant %+v", b.Metadata, want)
	}
}

func TestAbsentFieldsAreZero(t *testing.T) {
	for _, body := range []string{
		"",
		"<Title/><Series> </Series><Writer>, ,</Writer><Genre></Genre>",
		"<Volume>-1</Volume><Year>-1</Year><Month>-1</Month><Day>-1</Day>",
		"<Year>MMXII</Year>",
		`<x:Title xmlns:x="urn:other">Not ours</x:Title>`,
	} {
		if b := openInfo(t, body); !reflect.DeepEqual(b.Metadata, cbz.Metadata{}) {
			t.Errorf("%s: got %+v", body, b.Metadata)
		}
	}
}

func TestNoComicInfoIsEmptyMetadata(t *testing.T) {
	if b := open(t, entry{"1.jpg", "one"}); !reflect.DeepEqual(b.Metadata, cbz.Metadata{}) {
		t.Errorf("got %+v", b.Metadata)
	}
}

func TestNumberIsKeptAsWritten(t *testing.T) {
	for _, n := range []string{"-1", "0", "007", "0.5", "1A"} {
		if b := openInfo(t, "<Number>"+n+"</Number>"); b.Number != n {
			t.Errorf("got %q, want %q", b.Number, n)
		}
	}
}

func TestTextAroundACommentIsRead(t *testing.T) {
	if b := openInfo(t, "<Title>Old <!-- x --><![CDATA[& New]]></Title>"); b.Title != "Old & New" {
		t.Errorf("got %q", b.Title)
	}
}

// The layout and spelling of a scene release tagged from Amazon.
func TestFolderedArchiveWithLowercaseElement(t *testing.T) {
	b := open(t,
		entry{"Saga v02/", ""},
		entry{"Saga v02/ComicInfo.xml", "\ufeff<?xml version='1.0' encoding='utf-8'?>\n<ComicInfo><Series>Saga </Series><writer>Brian K. Vaughan</writer></ComicInfo>"},
		entry{"Saga v02/p1.jpg", "one"},
	)

	if b.Series != "Saga" || !slices.Equal(b.Writers, []string{"Brian K. Vaughan"}) {
		t.Errorf("got series %q, writers %q", b.Series, b.Writers)
	}
}

func TestComicInfoNearestTheRootWins(t *testing.T) {
	b := open(t,
		entry{"a/ComicInfo.xml", "<ComicInfo><Title>Nested</Title></ComicInfo>"},
		entry{"__MACOSX/ComicInfo.xml", "junk"},
		entry{"comicinfo.XML", "<ComicInfo><Title>Root</Title></ComicInfo>"},
		entry{"1.jpg", "one"},
	)

	if b.Title != "Root" {
		t.Errorf("got %q", b.Title)
	}
}

func TestPagesAreInReadingOrder(t *testing.T) {
	f, err := cbz.OpenFile(write(t,
		entry{"p10.jpg", "ten"},
		entry{"P9.PNG", "nine"},
		entry{"notes.txt", "x"},
		entry{"__MACOSX/._p1.jpg", "x"},
		entry{"._p1.jpg", "x"},
		entry{"p001.webp", "one"},
		entry{"p99999999999999999999999.jpg", "last"},
	))
	must(t, err)

	defer f.Close()

	want := []string{"p001.webp", "P9.PNG", "p10.jpg", "p99999999999999999999999.jpg"}
	if got := f.Pages(); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	cover, err := f.Cover()
	must(t, err)

	if string(cover) != "one" || f.CoverPath() != "p001.webp" || f.Size("p001.webp") != 3 {
		t.Errorf("cover %q at %q, %d bytes", cover, f.CoverPath(), f.Size("p001.webp"))
	}
}

func TestOpenRefusals(t *testing.T) {
	notZip := filepath.Join(t.TempDir(), "c.cbz")
	must(t, os.WriteFile(notZip, []byte("Rar!"), 0o644))

	huge := "<ComicInfo>" + strings.Repeat(" ", 16<<20) + "</ComicInfo>"

	for name, tc := range map[string]struct {
		path string
		want error
	}{
		"not a zip":            {notZip, cbz.ErrNotCBZ},
		"no pages":             {write(t, entry{"ComicInfo.xml", "<ComicInfo/>"}), cbz.ErrNotCBZ},
		"oversized":            {write(t, entry{"1.jpg", "one"}, entry{"ComicInfo.xml", huge}), cbz.ErrTooLarge},
		"broken ComicInfo.xml": {write(t, entry{"1.jpg", "one"}, entry{"ComicInfo.xml", "<ComicInfo>"}), nil},
		"another document":     {write(t, entry{"1.jpg", "one"}, entry{"ComicInfo.xml", "<html/>"}), nil},
	} {
		b, err := cbz.Open(tc.path)
		if err == nil {
			b.Close()
			t.Errorf("%s: opened", name)
		} else if tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

func TestClosed(t *testing.T) {
	b := openInfo(t, "")
	must(t, b.Close())

	_, readErr := b.ReadAt(make([]byte, 1), 0)
	_, coverErr := b.Cover()

	for _, err := range []error{readErr, coverErr, b.Close()} {
		if !errors.Is(err, cbz.ErrClosed) {
			t.Errorf("got %v", err)
		}
	}

	if !b.Closed() {
		t.Error("Closed is false")
	}
}
