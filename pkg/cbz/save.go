package cbz

import (
	"archive/zip"
	"cmp"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
	"github.com/ramblingenzyme/ebookfs/internal/zipfile"
)

// SaveTempPattern names the temporary file Save builds beside the original, in
// os.CreateTemp form. A crash during Save leaves one behind.
const SaveTempPattern = ".cbz-save-*.tmp"

// Save writes the fields that changed since Open. If nothing changed, the file
// is not touched. A CBZ with no ComicInfo.xml is given one at the archive's
// root.
//
// The write is atomic. Save builds a SaveTempPattern file next to the original,
// checks that it opens and reads back the Book's metadata, then renames it over
// the original. If any step fails, the original is unchanged.
//
// After Save, the Book reads from the new file, and a later Save compares
// against the values just written.
func (b *Book) Save() error {
	if b.File == nil || b.closed {
		return fmt.Errorf("saving: %w", ErrClosed)
	}

	want := b.elements()
	if slices.Equal(want, b.saved) {
		return nil
	}

	if err := b.save(want); err != nil {
		return fmt.Errorf("saving %s: %w", b.path, err)
	}

	return nil
}

func (b *Book) save(want []element) error {
	info, err := b.parseComicInfo()
	if err != nil {
		return err
	}

	for i, e := range want {
		if e == b.saved[i] {
			continue
		}

		if err := b.check(e); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrInvalidValue, e.name, err)
		}

		info.set(e.name, e.value)
	}

	data, err := info.doc.WriteToBytes()
	if err != nil {
		return err
	}

	return b.replace(data, want)
}

// element is a field as ComicInfo.xml holds it.
type element struct{ name, value string }

// elements lists every field, in a fixed order, as Open would read it back.
func (m *Metadata) elements() []element {
	volume := collapse(m.Volume)
	if volume == noVolume {
		volume = ""
	}

	return []element{
		{"Title", collapse(m.Title)},
		{"Series", collapse(m.Series)},
		{"Number", collapse(m.Number)},
		{"Volume", volume},
		{"Summary", strings.TrimSpace(m.Summary)},
		{"Year", datePart(m.Date.Year)},
		{"Month", datePart(m.Date.Month)},
		{"Day", datePart(m.Date.Day)},
		{"Writer", joinList(m.Writers)},
		{"Publisher", collapse(m.Publisher)},
		{"Genre", joinList(m.Genres)},
		{"LanguageISO", collapse(m.Language)},
	}
}

// joinList drops blanks and repeats (adrs/0037).
func joinList(vs []string) string {
	var out []string

	for _, v := range vs {
		if v = collapse(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}

	return strings.Join(out, ", ")
}

func datePart(n int) string {
	if n == 0 {
		return ""
	}

	return strconv.Itoa(n)
}

// check refuses a changed value that would not read back as it was set, or that
// the schema's type for the element does not allow.
func (b *Book) check(e element) error {
	if err := xmltree.CheckText(e.value); err != nil {
		return err
	}

	switch e.name {
	case "Writer":
		return checkList(b.Writers)
	case "Genre":
		return checkList(b.Genres)
	case "Volume":
		if n, err := strconv.ParseInt(e.value, 10, 32); e.value != "" && (err != nil || n < 0) {
			return fmt.Errorf("%q is not a whole number", e.value)
		}
	case "Year", "Month", "Day":
		return b.Date.check()
	}

	return nil
}

func checkList(vs []string) error {
	for _, v := range vs {
		if strings.Contains(v, ",") {
			return fmt.Errorf("%q holds a comma, which separates values", v)
		}
	}

	return nil
}

func (d Date) check() error {
	if d.Month != 0 && d.Year == 0 {
		return errors.New("a month needs a year")
	}

	if d.Day != 0 && d.Month == 0 {
		return errors.New("a day needs a month")
	}

	full := fmt.Sprintf("%04d-%d-%d", d.Year, cmp.Or(d.Month, 1), cmp.Or(d.Day, 1))
	if _, err := time.Parse("2006-1-2", full); err != nil {
		return fmt.Errorf("%d-%d-%d is not a date", d.Year, d.Month, d.Day)
	}

	return nil
}

func (b *Book) replace(comicInfo []byte, want []element) error {
	var nb *Book

	err := atomicfs.Rewrite(b.path, SaveTempPattern,
		func(w io.Writer) error { return b.writeArchive(w, comicInfo) },
		func(tmp string) (err error) {
			if nb, err = Open(tmp); err != nil {
				return fmt.Errorf("the rewritten cbz does not open: %w", err)
			}

			if !slices.Equal(nb.saved, want) {
				return errors.New("the rewritten cbz does not read back the metadata set")
			}

			return nil
		})
	if err != nil {
		if nb != nil {
			nb.Close()
		}

		return err
	}

	// nb's descriptor follows the file through the rename.
	b.file.Close()

	nb.path = b.path
	*b.File = *nb.File
	nb.File = b.File
	*b = *nb

	return nil
}

// writeArchive copies every entry but ComicInfo.xml, which it rewrites, or
// appends if there is none.
func (b *Book) writeArchive(w io.Writer, comicInfo []byte) error {
	zw := zip.NewWriter(w)

	if err := zw.SetComment(b.zip.Comment); err != nil {
		return err
	}

	if err := zipfile.Copy(zw, b.zip.File, map[string][]byte{b.info: comicInfo}); err != nil {
		return err
	}

	if b.info == "" {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: comicInfoName, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}

		if _, err := w.Write(comicInfo); err != nil {
			return err
		}
	}

	return zw.Close()
}
