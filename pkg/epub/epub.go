// Package epub reads and edits the metadata of an EPUB file: the title,
// authors, series, description, language, publisher, rights, subjects,
// contributors and publication date in the package document, and the cover
// image.
//
// OpenFile opens only the archive, which is enough to read its entries. Open
// also parses the package document, which reading or changing metadata needs.
//
// Save copies every entry it does not rewrite unchanged, and a rewritten entry
// keeps its namespace declarations, unknown metadata and CDATA sections.
// The archive keeps its entry order, and each entry its modification time and
// compression.
//
// Values are reported exactly as the file states them. A book with no title
// has an empty Title rather than failing to open.
package epub

import (
	"errors"
	"image"
	"maps"
	"slices"
)

// SaveTempPattern names the temporary file Save builds beside the original,
// in os.CreateTemp form. A crash during Save leaves one behind.
const SaveTempPattern = ".epub-save-*.tmp"

var (
	// ErrNoCover is returned by Cover and SetCover when the book has no cover
	// image.
	ErrNoCover = errors.New("no cover in epub")
	// ErrUneditable wraps a refusal the file itself causes, such as a
	// signature or an encrypted entry. No value the caller passes avoids it.
	ErrUneditable = errors.New("refusing to edit")
	// ErrInvalidValue wraps a refusal of a value the caller passed, such as a
	// character XML 1.0 cannot represent. A different value can succeed.
	ErrInvalidValue = errors.New("value cannot be written")
)

// Author is a creator with the "aut" MARC relator, or with no role.
type Author struct {
	Name     string
	SortName string // "" if the file has none; never derived
}

// Contributor is a secondary participant in the book, such as an editor,
// translator, or illustrator. Role is a MARC relator code (e.g. "edt",
// "trl") or "" if the file has none.
type Contributor struct {
	Name string
	Role string
}

// Series is the collection a book belongs to, and its position in it.
// Index is a string because EPUB 3.3 D.3.7 allows positions such as "2.2.1".
// It is reported as written, even when D.3.7 does not allow it.
type Series struct {
	Name  string
	Index string
}

// Metadata holds the editable bibliographic fields of an EPUB. It is embedded
// in Book so field access like b.Title works via promotion.
type Metadata struct {
	Title        string
	SortTitle    string // "" if the file has none; set "" to remove it
	Authors      []Author
	Series       *Series // nil if the book is in no series; set nil to remove it
	Description  string  // "" is an empty element, not a missing one
	Language     string
	Publisher    string
	Rights       string
	Subjects     []string      // empty, never nil, when read from a file with none
	Contributors []Contributor // empty, never nil, when read from a file with none
}

// Book is an open epub with its metadata. Change a field and call Save to
// write it. A Book is not safe for concurrent use.
type Book struct {
	*File
	Metadata

	saved     Metadata // what the file holds, for change detection
	pubdate   string
	ids       map[string]string
	cover     coverItem
	newCover  []byte
	coverSize image.Point
}

// Open opens the epub at path and parses its package document. A book is never
// rejected for what its metadata says.
func Open(p string) (_ *Book, err error) {
	f, err := OpenFile(p)
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			f.Close()
		}
	}()

	b := &Book{File: f}
	if err := b.load(); err != nil {
		return nil, err
	}

	return b, nil
}

// load reads the Book from its package document, dropping any unsaved edit.
func (b *Book) load() error {
	pkg, err := b.parsePackage()
	if err != nil {
		return err
	}

	b.Metadata = readMetadata(pkg)
	b.saved = b.Metadata.clone()
	b.pubdate = readPubdate(pkg)
	b.ids = readIdentifiers(pkg)
	b.cover = findCover(b.File, pkg)
	b.newCover = nil

	return nil
}

// Pubdate returns the publication date exactly as the file writes it. It is ""
// if the file has none, or has several and none can be chosen.
func (b *Book) Pubdate() string { return b.pubdate }

// Identifiers returns the book's identifiers keyed by scheme, such as "isbn"
// or "uuid". One with no scheme is keyed by its XML id, or else by "unknown",
// "unknown-2" and so on (adrs/0024-identifiers-keyed-by-scheme.md).
//
// Identifiers are read-only, since they state the book's published identity.
// Changing the map does not change the file.
func (b *Book) Identifiers() map[string]string { return maps.Clone(b.ids) }

func (m Metadata) clone() Metadata {
	m.Authors = slices.Clone(m.Authors)
	m.Subjects = slices.Clone(m.Subjects)
	m.Contributors = slices.Clone(m.Contributors)

	if m.Series != nil {
		s := *m.Series
		m.Series = &s
	}

	return m
}
