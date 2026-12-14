package index

import (
	"fmt"
	"log/slog"
	"slices"
	"strconv"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

// The names queries and filters refer to; the rest appear only in bookFields.
const (
	fieldTags     = "tags"
	fieldSubjects = "subjects"
)

// bookFields are the book's own fields stored in book_fields rather than in a
// table of their own: those not every format has (a CBZ has no rights, a PDF
// no cover entry), and the lists of plain strings. Writing and reading both
// walk this table, so a field added here is handled in both directions. A
// format's own fields may not use these names.
var bookFields = []bookField{
	text("rights", func(b *book.Book) *string { return &b.Rights }),
	text("cover_path", func(b *book.Book) *string { return &b.CoverPath }),
	integer("cover_size", func(b *book.Book) *int64 { return &b.CoverSize }),
	list(fieldTags, func(b *book.Book) *[]string { return &b.Meta.Tags }),
	list(fieldSubjects, func(b *book.Book) *[]string { return &b.Subjects }),
}

// bookField reads and writes one field as the values book_fields holds. get
// returns none for an empty value, so it is stored as no row.
type bookField struct {
	name string
	get  func(*book.Book) []string
	set  func(*book.Book, []string)
}

func text(name string, p func(*book.Book) *string) bookField {
	return bookField{
		name: name,
		get: func(b *book.Book) []string {
			if s := *p(b); s != "" {
				return []string{s}
			}

			return nil
		},
		set: func(b *book.Book, v []string) {
			*p(b) = ""
			if len(v) > 0 {
				*p(b) = v[0]
			}
		},
	}
}

// integer logs and zeroes a value that does not parse, as parseDateField does
// a date: only storedFields writes these rows, so a bad one means something
// else did.
func integer(name string, p func(*book.Book) *int64) bookField {
	return bookField{
		name: name,
		get: func(b *book.Book) []string {
			if n := *p(b); n != 0 {
				return []string{strconv.FormatInt(n, 10)}
			}

			return nil
		},
		set: func(b *book.Book, v []string) {
			*p(b) = 0

			if len(v) == 0 {
				return
			}

			n, err := strconv.ParseInt(v[0], 10, 64)
			if err != nil {
				slog.Warn("invalid integer field", "book_id", b.Meta.ID, "field", name, "value", v[0], "error", err)
				return
			}

			*p(b) = n
		},
	}
}

// list reads back as an empty slice, never nil, as the other multi-valued
// fields do.
func list(name string, p func(*book.Book) *[]string) bookField {
	return bookField{
		name: name,
		get:  func(b *book.Book) []string { return *p(b) },
		set:  func(b *book.Book, v []string) { *p(b) = orEmpty(v) },
	}
}

// storedFields is everything book_fields holds for b: its format's fields plus
// its bookFields.
func storedFields(b *book.Book) (map[string][]string, error) {
	out := make(map[string][]string, len(b.Fields)+len(bookFields))

	for name, values := range b.Fields {
		if slices.ContainsFunc(bookFields, func(f bookField) bool { return f.name == name }) {
			return nil, fmt.Errorf("book %d: format field %q collides with a book field", b.Meta.ID, name)
		}

		out[name] = values
	}

	for _, f := range bookFields {
		if v := f.get(b); len(v) > 0 {
			out[f.name] = v
		}
	}

	return out, nil
}

// takeBookFields is storedFields' inverse: it moves the bookFields out of
// fields onto b, and leaves the rest as b.Fields.
func takeBookFields(b *book.Book, fields map[string][]string) {
	for _, f := range bookFields {
		f.set(b, fields[f.name])
		delete(fields, f.name)
	}

	if len(fields) > 0 {
		b.Fields = fields
	}
}
