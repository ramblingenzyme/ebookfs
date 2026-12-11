package formats

import "github.com/ramblingenzyme/ebookfs/internal/book"

// Fields points at the fields of an open book file that take an edit the same
// way in every format.
type Fields struct {
	Title, SortTitle, Description, Language, Publisher, Rights *string

	Subjects *[]string
}

func (f Fields) Apply(e book.Edits) {
	// A new title clears the sort title, which described the old one, so this
	// runs before a SortTitle edit.
	if e.Title != nil && *e.Title != *f.Title {
		*f.Title, *f.SortTitle = *e.Title, ""
	}

	set(f.SortTitle, e.SortTitle)
	set(f.Description, e.Description)
	set(f.Language, e.Language)
	set(f.Publisher, e.Publisher)
	set(f.Rights, e.Rights)
	set(f.Subjects, e.Subjects)
}

func set[T any](field, edit *T) {
	if edit != nil {
		*field = *edit
	}
}

// Series has the fields of each format package's own Series, so a pointer to
// one converts to the other.
type Series struct {
	Name  string
	Index string
}

// Ref is the series as the library holds it. A position EPUB 3.3 D.3.7
// disallows is read as 1.
func (s *Series) Ref() *book.SeriesRef {
	if s == nil {
		return nil
	}

	index := s.Index
	if !book.ValidSeriesIndex(index) {
		index = "1"
	}

	return &book.SeriesRef{Name: s.Name, Index: index}
}

// Edit returns s, the series the file records, with e applied. An edit may set
// only the name or only the index, and the other is kept from s. It returns
// nil, clearing the series, when the result has no name. That includes an
// index edit on a book in no series.
func (s *Series) Edit(e book.Edits) *Series {
	var out Series
	if s != nil {
		out = *s
	}

	set(&out.Name, e.Series)
	set(&out.Index, e.SeriesIndex)

	if out.Name == "" {
		return nil
	}

	return &out
}
