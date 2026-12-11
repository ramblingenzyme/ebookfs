// Package book defines the internal book record types used by store, index,
// and library, and Edits, the partial update to one.
//
// Edits spans the whole record as Book does: the fields the file's metadata
// carries and the fields the meta.toml sidecar holds.
package book

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Format identifies the file format of a book.
type Format string

const (
	FormatEPUB Format = "epub"
)

// Formats lists every recognized format.
var Formats = []Format{FormatEPUB}

// Extension returns the file extension including the leading dot.
func (f Format) Extension() string { return "." + string(f) }

var mediaTypes = map[Format]string{
	FormatEPUB: "application/epub+zip",
}

// MediaType returns the format's IANA media type, or application/octet-stream
// for an unrecognized format.
func (f Format) MediaType() string {
	if t, ok := mediaTypes[f]; ok {
		return t
	}

	return "application/octet-stream"
}

// FormatFromExtension maps a file extension (".epub") to a Format, ignoring case.
func FormatFromExtension(ext string) (Format, bool) {
	for _, f := range Formats {
		if f.Extension() == strings.ToLower(ext) {
			return f, true
		}
	}

	return "", false
}

type Author struct {
	// TODO: remove with the next Library API change. Always 0: the index keeps
	// authors per book, as each file states them, with no table of people to
	// number.
	ID       int64
	Name     string
	SortName string
}

type SeriesRef struct {
	ID   int64
	Name string
	// Index is the book's position in the series, held as the string the epub
	// carries. EPUB 3.3 Appendix D.3.7 allows "a single xsd:unsignedInt or
	// series of decimal-separated numbers (e.g., 1 or 2.2.1)", and Example 89
	// notes that 98.4 means volume 98, issue 4, rather than the number 98.4.
	// A float represents neither, and parsing one collapses every multi-level
	// position to volume 1.
	Index string
}

const UnknownAuthor = "Unknown"

// A new status must also join Statuses, which every check and listing reads.
const (
	StatusUnread    = "unread"
	StatusReading   = "reading"
	StatusRead      = "read"
	StatusAbandoned = "abandoned"

	// DefaultStatus is the reading status assigned to newly ingested books.
	DefaultStatus = StatusUnread
)

// Statuses lists every valid reading status, in presentation order.
var Statuses = []string{StatusUnread, StatusReading, StatusRead, StatusAbandoned}

func IsValidStatus(s string) bool {
	return slices.Contains(Statuses, s)
}

// StatusList renders Statuses for error messages: "unread, reading, read, or
// abandoned".
func StatusList() string {
	return strings.Join(Statuses[:len(Statuses)-1], ", ") + ", or " + Statuses[len(Statuses)-1]
}

// AuthorSep joins co-authors in every name derived for filing. Those names must
// agree or a book is written under one name and looked up under another, so
// each reads the separator from here rather than spelling it.
const AuthorSep = " & "

// JoinAuthors renders authors as a display string joined by sep, skipping empty
// names and falling back to UnknownAuthor when none remain. Callers differ only
// in sep, AuthorSep for a name being filed and ", " for a log line, so the
// filter and fallback live here rather than being re-derived at each site.
func JoinAuthors(authors []Author, sep string) string {
	names := make([]string, 0, len(authors))
	for _, a := range authors {
		if a.Name != "" {
			names = append(names, a.Name)
		}
	}

	if len(names) == 0 {
		return UnknownAuthor
	}

	return strings.Join(names, sep)
}

// Contributor mirrors epub.Contributor.
type Contributor struct {
	Name string
	Role string
}

// Bib holds the bibliographic data parsed from the book's file.
type Bib struct {
	Title        string
	SortTitle    string
	Authors      []Author
	Series       *SeriesRef
	Language     string
	Publisher    string
	Rights       string
	Pubdate      string
	Description  string
	Subjects     []string
	Contributors []Contributor
	Identifiers  map[string]string
	CoverPath    string // zip-relative path to cover image; empty if none
	CoverSize    int64  // cover uncompressed size from zip central directory; 0 if unavailable
}

// File identifies the book's file on disk: where it lives, what format it is,
// and how large it is.
type File struct {
	Path   string // relative to the store root
	Format Format
	Size   int64 // file size on disk; 0 until observed
}

func (f File) Dir() string { return filepath.Dir(f.Path) }

func (f File) Filename() string { return filepath.Base(f.Path) }

// Meta mirrors the meta.toml sidecar schema.
type Meta struct {
	ID           int64     `toml:"id"`
	DateAdded    time.Time `toml:"date_added"`
	DateModified time.Time `toml:"date_modified"`
	Status       string    `toml:"status"`
	Rating       float64   `toml:"rating"`
	Tags         []string  `toml:"custom_tags"` // toml key preserved for file compatibility
}

// Book is the complete record for a book in the library: its file (File),
// what it says about itself (Bib), and its mutable sidecar state (Meta).
type Book struct {
	File
	Bib
	Meta Meta
	// Fields holds values only the book's format gives meaning to, by a name
	// the format owns; a multi-valued field keeps its values in order. It is
	// not on Bib because Bib is public API and these are not, yet: no Format
	// reads or writes them, so today it is always empty.
	Fields map[string][]string
}

func NewBook(bib Bib, meta Meta, f File) *Book {
	if bib.Authors == nil {
		bib.Authors = []Author{}
	} else {
		bib.Authors = slices.Clone(bib.Authors)
	}

	if bib.Identifiers == nil {
		bib.Identifiers = map[string]string{}
	} else {
		bib.Identifiers = maps.Clone(bib.Identifiers)
	}

	if meta.DateAdded.IsZero() {
		meta.DateAdded = time.Now().UTC().Truncate(time.Second)
	}

	if meta.DateModified.IsZero() {
		meta.DateModified = time.Now().UTC().Truncate(time.Second)
	}

	if meta.Status == "" {
		meta.Status = DefaultStatus
	}

	if meta.Tags == nil {
		meta.Tags = []string{}
	}

	return &Book{File: f, Bib: bib, Meta: meta}
}

// FirstOf returns a copy of xs that keeps only the first element for each key.
func FirstOf[T any, K comparable](xs []T, key func(T) K) []T {
	seen := make(map[K]bool, len(xs))

	return slices.DeleteFunc(slices.Clone(xs), func(x T) bool {
		k := key(x)
		repeat := seen[k]
		seen[k] = true

		return repeat
	})
}

func (b *Book) HasSeries() bool {
	return b != nil && b.Series != nil
}

func (b *Book) SeriesName() string {
	if !b.HasSeries() {
		return ""
	}

	return b.Series.Name
}
