// Package cbz reads the pages, cover and metadata of a CBZ file, a zip archive
// of comic page images described by a ComicInfo.xml entry, and edits the
// metadata.
//
// OpenFile opens only the archive, which is enough to list and read the pages.
// Open also parses ComicInfo.xml, which reading or changing metadata needs.
//
// Save rewrites ComicInfo.xml, or adds one, and copies every other entry
// unchanged.
//
// Values are reported as the file states them, apart from surrounding
// whitespace. A comic with no title has an empty Title rather than failing to
// open.
package cbz

import "fmt"

// Metadata holds the editable bibliographic fields of a ComicInfo.xml. It is embedded in
// Book so field access like b.Title works via promotion. A zero field means the
// file has none, and setting one removes the element.
type Metadata struct {
	Title  string
	Series string
	// Number is the issue number within the series. It is text, since issues
	// are numbered "1A", "0.5" and "-1".
	Number string
	// Volume is a number or a year, such as "2" or "2018". It is text so that a
	// value the file misspells is still reported.
	Volume    string
	Writers   []string
	Summary   string
	Publisher string
	Genres    []string
	Language  string // LanguageISO
	Date      Date
}

// Date is a publication date. A part the file leaves out, or holds as anything
// but a positive whole number, is 0.
type Date struct{ Year, Month, Day int }

// Book is an open CBZ with its metadata. Change a field and call Save to write
// it. A Book is not safe for concurrent use.
type Book struct {
	*File
	Metadata

	saved []element // what the file holds, for change detection
}

// Open opens the CBZ at path and parses its ComicInfo.xml. A comic is never
// rejected for what its metadata says, and one with no ComicInfo.xml has empty
// Metadata.
func Open(path string) (_ *Book, err error) {
	f, err := OpenFile(path)
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			f.Close()
		}
	}()

	info, err := f.parseComicInfo()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	m := info.metadata()

	return &Book{File: f, Metadata: m, saved: m.elements()}, nil
}
