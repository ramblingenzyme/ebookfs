package book

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"golang.org/x/text/language"

	"github.com/ramblingenzyme/ebookfs/internal/naming"
)

// Edits is a partial update to a Book's fields. A nil pointer leaves the field
// untouched; a non-nil pointer (including one to a zero value) applies the
// change. This lets a caller change exactly one field, just the title say,
// without having to supply the rest.
//
// A non-nil Series pointing at "" removes the series. SeriesIndex applied
// without Series ("index-only" edit) updates the position of the book's
// current series, resolved against the live snapshot under the per-book lock.
//
// SortTitle follows the same nil/empty rules. Changing Title without a SortTitle
// clears the sort title, which described the old one.
type Edits struct {
	// Bib fields (written to the book's file).
	Title        *string
	SortTitle    *string
	Description  *string
	Language     *string
	Publisher    *string
	Rights       *string
	Authors      *[]Author
	Series       *string
	SeriesIndex  *string
	Subjects     *[]string
	Contributors *[]Contributor
	Fields       *map[string][]string // the format's own; a name with no values is cleared

	Cover *[]byte

	// Meta fields (written to the meta.toml sidecar).
	Status *string
	Rating *float64
	Tags   *[]string
}

// Normalized returns a copy of e with the persisted-precision rules applied:
// ratings are stored to 2 decimal places. Rounding is a storage policy the
// library enforces on every edit, not a parsing concern re-implemented by each
// frontend. NaN/Inf survive rounding and are rejected by Validate.
//
// The series index is not rounded: it is the string the file carries, and a
// multi-level position such as 2.2.1 has no precision to round to.
func (e Edits) Normalized() Edits {
	if e.Rating != nil {
		r := math.Round(*e.Rating*100) / 100
		e.Rating = &r
	}

	return e
}

// HasBibEdits reports whether e sets a field the book's file carries, other
// than the cover. It clears the fields that live elsewhere, so a new bib field
// counts with no change here, but a new meta.toml field must be cleared too.
// Missed, it opens the file for an edit that changes nothing in it, and a
// signed file refuses that edit.
func (e Edits) HasBibEdits() bool {
	// This method has a value receiver, not a pointer receiver, so e is
	// already a copy.
	e.Cover, e.Status, e.Rating, e.Tags = nil, nil, nil, nil
	return e != Edits{}
}

func (e Edits) HasCoverEdit() bool { return e.Cover != nil }

// Apply returns b with e's bib fields set. It does not set the cover, which b
// names by its path in the file. b's slices and maps are left as they were.
func (e Edits) Apply(b Bib) Bib {
	if e.Title != nil && *e.Title != b.Title {
		b.SortTitle = ""
	}

	set(&b.Title, e.Title)
	set(&b.SortTitle, e.SortTitle)
	set(&b.Description, e.Description)
	set(&b.Language, e.Language)
	set(&b.Publisher, e.Publisher)
	set(&b.Rights, e.Rights)
	set(&b.Authors, e.Authors)
	set(&b.Subjects, e.Subjects)
	set(&b.Contributors, e.Contributors)

	if e.Series != nil || e.SeriesIndex != nil {
		s := deref(b.Series)
		set(&s.Name, e.Series)
		set(&s.Index, e.SeriesIndex)

		b.Series = &s
		// The index can name a series the file lacks, as after a hand edit. An
		// index-only edit then has no name to go with it.
		if s.Name == "" {
			b.Series = nil
		}
	}

	if e.Fields != nil {
		fields := map[string][]string{}
		maps.Copy(fields, b.Fields)
		maps.Copy(fields, *e.Fields)
		maps.DeleteFunc(fields, func(_ string, values []string) bool { return len(values) == 0 })
		b.Fields = fields
	}

	return b
}

func set[T any](field, value *T) {
	if value != nil {
		*field = *value
	}
}

// Field names a field only some formats write (ADR-0040).
type Field string

// FieldVolume is a comic's volume, a format's own field. It is found in
// Bib.Fields, where the ones below have a struct field each.
const FieldVolume Field = "volume"

const (
	FieldSortTitle       Field = "sort_title"
	FieldRights          Field = "rights"
	FieldAuthorSort      Field = "author_sort"
	FieldContributors    Field = "contributors"
	FieldContributorRole Field = "contributor_role"
	FieldCover           Field = "cover"
)

// OptionalFields returns the fields outside the core that e gives a value.
// Clearing one does not count, since a format without it loses nothing. Every
// name in e.Fields counts, so a misspelled one is refused.
func (e Edits) OptionalFields() []Field {
	var fields []Field

	add := func(f Field, set bool) {
		if set {
			fields = append(fields, f)
		}
	}
	add(FieldSortTitle, deref(e.SortTitle) != "")
	add(FieldRights, deref(e.Rights) != "")
	add(FieldAuthorSort, slices.ContainsFunc(deref(e.Authors), func(a Author) bool { return a.SortName != "" }))
	add(FieldContributors, len(deref(e.Contributors)) > 0)
	add(FieldContributorRole, slices.ContainsFunc(deref(e.Contributors), func(c Contributor) bool { return c.Role != "" }))
	add(FieldCover, e.Cover != nil)

	for _, name := range slices.Sorted(maps.Keys(deref(e.Fields))) {
		add(Field(name), true)
	}

	return fields
}

// deref returns the zero value for nil.
func deref[T any](p *T) T {
	if p == nil {
		p = new(T)
	}

	return *p
}

// FieldError pairs a field name with a human-readable validation error message,
// so frontends can display feedback next to the relevant field.
type FieldError struct {
	Field   string
	Message string
}

func (fe FieldError) Error() string { return fe.Field + ": " + fe.Message }

// ValidationError collects per-field validation errors from Validate(). It
// satisfies the error interface for simple "if err != nil" checks; callers can
// use errors.As to recover the structured field map.
type ValidationError []FieldError

func (ve ValidationError) Error() string {
	switch len(ve) {
	case 0:
		return ""
	case 1:
		return ve[0].Error()
	}

	var s strings.Builder

	for i, fe := range ve {
		if i > 0 {
			s.WriteString("; ")
		}

		s.WriteString(fe.Field)
		s.WriteString(": ")
		s.WriteString(fe.Message)
	}

	return s.String()
}

// fieldValidator pairs a field name with its validation function.
type fieldValidator struct {
	field    string
	validate func() string // returns error message or ""
}

// Validate applies the rules every format shares. formats.Validate adds those
// of the book's own format.
func Validate(e Edits, b *Book) *ValidationError {
	validators := []fieldValidator{
		{"status", e.validateStatus},
		{"rating", e.validateRating},
		{"title", e.validateTitle},
		{"authors", e.validateAuthors},
		{"tags", e.validateTags},
		{"subjects", e.validateSubjects},
		{"contributors", e.validateContributors},
		{"language", e.validateLanguage},
		{"fields", e.validateFields},
		{"cover", func() string { return e.validateCover(b) }},
		{"series_index", func() string { return e.validateSeriesIndex(b) }},
	}

	var ve ValidationError

	for _, v := range validators {
		if msg := v.validate(); msg != "" {
			ve = append(ve, FieldError{Field: v.field, Message: msg})
		}
	}

	if len(ve) == 0 {
		return nil
	}

	return &ve
}

func (e Edits) validateStatus() string {
	if e.Status != nil && !IsValidStatus(*e.Status) {
		return fmt.Sprintf("invalid status %q: must be %s", *e.Status, StatusList())
	}

	return ""
}

func (e Edits) validateRating() string {
	if e.Rating == nil {
		return ""
	}
	// NaN compares false against both bounds, and once persisted it bricks the
	// index (SQLite binds NaN as NULL, violating the NOT NULL rating column),
	// so it must be rejected here.
	if math.IsNaN(*e.Rating) || *e.Rating < 0 || *e.Rating > 5 {
		return fmt.Sprintf("invalid rating %g: must be 0-5", *e.Rating)
	}

	return ""
}

func (e Edits) validateTitle() string {
	if e.Title != nil && strings.TrimSpace(*e.Title) == "" {
		return "title must not be empty"
	}

	return ""
}

func (e Edits) validateAuthors() string {
	if e.Authors == nil {
		return ""
	}

	if len(*e.Authors) == 0 {
		return "at least one author is required"
	}

	for i, a := range *e.Authors {
		if strings.TrimSpace(a.Name) == "" {
			return fmt.Sprintf("author %d has an empty name", i+1)
		}
	}

	name := func(a Author) string { return strings.TrimSpace(a.Name) }
	if i := firstRepeat(*e.Authors, name); i >= 0 {
		return fmt.Sprintf("author %d duplicates %q", i+1, name((*e.Authors)[i]))
	}

	return ""
}

// validateTags rejects a tag naming.CanName refuses. A frontend groups books by
// tag, and naming.PathSafe gives every value that trims away, "." and ".."
// among them, one placeholder, so accepting them files unrelated tags together.
func (e Edits) validateTags() string {
	if e.Tags == nil {
		return ""
	}

	for i, t := range *e.Tags {
		if strings.TrimSpace(t) == "" {
			return fmt.Sprintf("tag %d is empty", i+1)
		}

		if naming.NamesNothing(t) {
			return fmt.Sprintf("tag %d is %q, which is only dots and whitespace", i+1, t)
		}

		if !naming.CanName(t) {
			return fmt.Sprintf("tag %d is %q, which contains a control character", i+1, t)
		}
	}

	if i := firstRepeat(*e.Tags, strings.TrimSpace); i >= 0 {
		return fmt.Sprintf("tag %d duplicates %q", i+1, strings.TrimSpace((*e.Tags)[i]))
	}

	return ""
}

func (e Edits) validateSubjects() string {
	if e.Subjects == nil {
		return ""
	}

	if i := firstRepeat(*e.Subjects, strings.TrimSpace); i >= 0 {
		return fmt.Sprintf("subject %d duplicates %q", i+1, strings.TrimSpace((*e.Subjects)[i]))
	}

	return ""
}

// validateContributors rejects one person credited twice in the same role. A
// person may hold several roles, so the key is the pair.
func (e Edits) validateContributors() string {
	if e.Contributors == nil {
		return ""
	}

	cs := *e.Contributors
	i := firstRepeat(cs, func(c Contributor) Contributor { return c })

	switch {
	case i < 0:
		return ""
	case cs[i].Role == "":
		return fmt.Sprintf("contributor %d duplicates %q", i+1, cs[i].Name)
	default:
		return fmt.Sprintf("contributor %d duplicates %q as %s", i+1, cs[i].Name, cs[i].Role)
	}
}

// firstRepeat returns the index of the first element whose key an earlier one
// shares, or -1.
func firstRepeat[T any, K comparable](xs []T, key func(T) K) int {
	seen := make(map[K]bool, len(xs))
	for i, x := range xs {
		k := key(x)
		if seen[k] {
			return i
		}

		seen[k] = true
	}

	return -1
}

// validateLanguage allows "", which clears the language in a format that can go
// without one.
func (e Edits) validateLanguage() string {
	if deref(e.Language) == "" {
		return ""
	}

	if _, err := language.Parse(strings.TrimSpace(*e.Language)); err != nil {
		return fmt.Sprintf("language %q is not a recognised BCP 47 / ISO 639 code", *e.Language)
	}

	return ""
}

// validateFields refuses a name that Edits has a field for, which a format
// would accept and then ignore.
func (e Edits) validateFields() string {
	for name := range deref(e.Fields) {
		switch Field(name) {
		case FieldSortTitle, FieldRights, FieldAuthorSort, FieldContributors, FieldContributorRole, FieldCover:
			return fmt.Sprintf("%q is not a format's own field", name)
		case FieldVolume:
		}
	}

	return ""
}

func (e Edits) validateCover(b *Book) string {
	if e.Cover == nil {
		return ""
	}

	if len(*e.Cover) == 0 {
		return "cover image must not be empty"
	}

	if b.CoverPath == "" {
		return "book has no cover to replace"
	}

	return ""
}

// validateSeriesIndex leaves the position's syntax to the format.
func (e Edits) validateSeriesIndex(b *Book) string {
	if e.SeriesIndex == nil {
		return ""
	}

	switch {
	case e.Series != nil && *e.Series == "":
		return "series index set while clearing the series"
	case e.Series == nil && b.Series == nil:
		return "book has no series to set an index on"
	}

	return ""
}
