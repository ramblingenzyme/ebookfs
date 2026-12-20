// Package pdf reads and edits the document metadata of a PDF file: the title,
// authors, description, subjects, keywords, language, publisher, rights,
// contributors, sort title, author sort and series. It also reads the creation
// and publication dates and the identifiers.
//
// A PDF keeps metadata in two places: the document information dictionary
// (ISO 32000-2 §14.3.3) and the XMP metadata stream (§14.3.2). Each field is
// read from the XMP stream, falling back to the information dictionary, or
// from the dictionary first when its ModDate is later than the stream's
// MetadataDate, since then a tool that knew only the dictionary edited it
// last. Save writes every source that disagrees with the Book, so both agree
// afterwards.
//
// OpenFile opens only the file structure, which is enough to read its bytes.
// Open also reads the metadata, which reading or changing it needs.
//
// Save appends an incremental update (§7.5.6) rather than rewriting the file,
// so every byte of the original survives, followed by the changed objects.
//
// Values are reported exactly as the file states them. A document with no
// title has an empty Title rather than failing to open.
package pdf

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ramblingenzyme/ebookfs/internal/identifier"
)

// SaveTempPattern names the temporary file Save builds beside the original,
// in os.CreateTemp form. A crash during Save leaves one behind.
const SaveTempPattern = ".pdf-save-*.tmp"

var (
	// ErrNotPDF wraps a failure to read the file as PDF syntax.
	ErrNotPDF = errors.New("not a valid pdf")
	// ErrClosed is returned by a File's methods after Close.
	ErrClosed = errors.New("pdf file is closed")
)

var (
	// ErrUneditable wraps a refusal the file itself causes, such as a
	// signature or an XMP packet that cannot be parsed. No value the caller
	// sets avoids it.
	ErrUneditable = errors.New("refusing to edit")
	// ErrInvalidValue wraps a refusal of a value the caller set, such as a
	// character XML 1.0 cannot represent. A different value can succeed.
	ErrInvalidValue = errors.New("value cannot be written")
)

// ErrEncrypted is returned by Open for an encrypted PDF (§7.6), whose
// information dictionary strings cannot be read without decrypting them.
var ErrEncrypted = errors.New("pdf is encrypted")

// Metadata holds the editable document metadata of a PDF. It is embedded in
// Book so field access like b.Title works via promotion. An empty string or
// slice means the file has none, and setting one removes the field.
type Metadata struct {
	Title string
	// Authors is dc:creator, or the information dictionary's Author as a
	// single entry, since that is one string with no defined separator.
	Authors []string
	// Description is dc:description, or the information dictionary's
	// Subject, which §14.3.3 maps to it.
	Description string
	// Subjects is dc:subject, which has no information dictionary entry.
	Subjects []string
	// Keywords is pdf:Keywords or the information dictionary's Keywords: one
	// string, in whatever form the writer chose.
	Keywords string
	// Language is dc:language, or the catalog's Lang (§7.7.2).
	Language     string
	Publisher    string
	Rights       string
	Contributors []string
	// SortTitle is calibre:title_sort, which calibre writes into every PDF
	// it edits. No standard property holds a sort title.
	SortTitle string
	// AuthorSort is calibre:author_sort: one string for all the authors,
	// such as "Doe, Jane & Roe, Rick", as calibre writes it. It is never
	// split per author, since nothing in the file says how.
	AuthorSort string
	// Series is calibre:series, nil if the document is in none. Set nil to
	// remove it.
	Series *Series
}

// Series is the collection a document belongs to, and its position in it.
// Index is calibre:series_index as written, such as "2.00", or "" if the file
// has none.
type Series struct {
	Name  string
	Index string
}

// Book is an open PDF with its metadata. Change a field and call Save to
// write it. A Book is not safe for concurrent use.
type Book struct {
	*File
	Metadata

	saved   Metadata
	catalog dict
	info    dict
	packet  *packet
	// packetErr is why the file's packet could not be read. Save refuses
	// with it, since replacing the packet would lose what it holds.
	packetErr error
	// inPacket and inInfo are what each store says, before precedence.
	// inInfo holds Language from the catalog, and Authors as one entry.
	inPacket, inInfo Metadata
	created, pubdate string
	ids              identifier.Set
}

// Open opens the PDF at path and reads its metadata. A document is never
// rejected for what its metadata says, and an XMP packet that cannot be parsed
// is ignored until Save would have to rewrite it.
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

	b, err := read(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}

	return b, nil
}

// CreationDate returns the creation date exactly as the file writes it,
// chosen as the other fields are: xmp:CreateDate in ISO 8601 form, such as
// "2014-03-14T12:42:11+01:00", or the information dictionary's CreationDate
// in §7.9.4 form, such as "D:20140314124211+01'00". It is "" if the file has
// neither.
func (b *Book) CreationDate() string { return b.created }

// Identifiers returns the document's identifiers keyed by scheme, such
// as "isbn" or "doi", as pkg/epub keys them. One with no scheme is keyed
// "unknown", then "unknown-2" and so on.
//
// Identifiers are read-only, since they state the work's published identity.
// Changing the map does not change the file.
func (b *Book) Identifiers() map[string]string { return maps.Clone(b.ids) }

// Pubdate returns the publication date exactly as the file writes it:
// dc:date, which calibre writes, or failing that PRISM's publicationDate,
// which publishers write. It is "" if the file has neither. The information
// dictionary has no publication date; CreationDate is when the file was made.
func (b *Book) Pubdate() string { return b.pubdate }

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

// normalized is m as a read would report it once written: a blank value
// counts as none, and a series needs a name.
func (m Metadata) normalized() Metadata {
	m = m.clone()

	for _, f := range fields {
		l := slices.DeleteFunc(slices.Clone(f.get(&m)), func(s string) bool { return nonBlank(s) == "" })
		if len(l) == 0 {
			l = nil
		}

		f.set(&m, l)
	}

	if m.Series != nil {
		m.Series.Index = nonBlank(m.Series.Index)
		if nonBlank(m.Series.Name) == "" {
			m.Series = nil
		}
	}

	return m
}

// field is one Metadata field and where a PDF keeps it: an XMP property,
// written in form ("Alt", "Bag", "Seq", or "" for a simple value), and the
// entry §14.3.3 or §7.7.2 maps to it, if any. A value travels as a list, so
// a string field's holds at most one item.
type field struct {
	ns, local, form string
	// entry is the information dictionary's key, or the catalog's if
	// inCatalog. "" means the field has none.
	entry     name
	inCatalog bool
	// single marks a string field, whose XMP property gives one value.
	single bool
	get    func(*Metadata) []string
	set    func(*Metadata, []string)
}

// fields leaves out Series, whose XMP form is calibre's structure and which
// has no entry.
var fields = []field{
	textField(dcNS, "title", "Alt", "Title", func(m *Metadata) *string { return &m.Title }),
	listField(dcNS, "creator", "Seq", "Author", func(m *Metadata) *[]string { return &m.Authors }),
	textField(dcNS, "description", "Alt", "Subject", func(m *Metadata) *string { return &m.Description }),
	listField(dcNS, "subject", "Bag", "", func(m *Metadata) *[]string { return &m.Subjects }),
	textField(pdfNS, "Keywords", "", "Keywords", func(m *Metadata) *string { return &m.Keywords }),
	inCatalog(textField(dcNS, "language", "Bag", "Lang", func(m *Metadata) *string { return &m.Language })),
	textField(dcNS, "publisher", "Bag", "", func(m *Metadata) *string { return &m.Publisher }),
	textField(dcNS, "rights", "Alt", "", func(m *Metadata) *string { return &m.Rights }),
	listField(dcNS, "contributor", "Bag", "", func(m *Metadata) *[]string { return &m.Contributors }),
	textField(calibreNS, "title_sort", "", "", func(m *Metadata) *string { return &m.SortTitle }),
	textField(calibreNS, "author_sort", "", "", func(m *Metadata) *string { return &m.AuthorSort }),
}

func textField(ns, local, form string, entry name, p func(*Metadata) *string) field {
	return field{
		ns: ns, local: local, form: form, entry: entry, single: true,
		get: func(m *Metadata) []string { return nonEmpty(*p(m)) },
		set: func(m *Metadata, v []string) { *p(m) = strings.Join(v[:min(1, len(v))], "") },
	}
}

func listField(ns, local, form string, entry name, p func(*Metadata) *[]string) field {
	return field{
		ns: ns, local: local, form: form, entry: entry,
		get: func(m *Metadata) []string { return *p(m) },
		set: func(m *Metadata, v []string) { *p(m) = v },
	}
}

func inCatalog(f field) field {
	f.inCatalog = true
	return f
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}

	return []string{s}
}
