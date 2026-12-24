package library

import (
	"slices"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/index"
)

// Book is a read-only snapshot of a book. Library's doc says when a caller
// needs a fresh one.
type Book = book.ImmutableBook

type (
	Edits           = book.Edits
	ValidationError = book.ValidationError
	FieldError      = book.FieldError
	Query           = index.Query
	Order           = index.Order
)

type (
	AuthorFilter    = index.AuthorFilter
	TagFilter       = index.TagFilter
	SeriesFilter    = index.SeriesFilter
	StatusFilter    = index.StatusFilter
	SubjectFilter   = index.SubjectFilter
	PublisherFilter = index.PublisherFilter
	LanguageFilter  = index.LanguageFilter
	IDFilter        = index.IDFilter
	TitleFilter     = index.TitleFilter
)

type (
	Bib         = book.Bib
	Stats       = index.Stats
	Facet       = index.Facet
	Author      = book.Author
	Contributor = book.Contributor
	Series      = book.SeriesRef
	Format      = book.Format
	Field       = book.Field
)

const (
	FormatEPUB = book.FormatEPUB
	FormatPDF  = book.FormatPDF
	FormatCBZ  = book.FormatCBZ
)

const (
	FieldSortTitle       = book.FieldSortTitle
	FieldRights          = book.FieldRights
	FieldAuthorSort      = book.FieldAuthorSort
	FieldContributors    = book.FieldContributors
	FieldContributorRole = book.FieldContributorRole
	FieldCover           = book.FieldCover
	FieldVolume          = book.FieldVolume
)

// Reader is an open book file. It shows the book as it was when opened.
type Reader = formats.Reader

const (
	StatusUnread    = book.StatusUnread
	StatusReading   = book.StatusReading
	StatusRead      = book.StatusRead
	StatusAbandoned = book.StatusAbandoned
)

// StatusList renders the reading statuses, so a validation error and the ctl
// help name the same set.
var StatusList = book.StatusList

// Statuses returns the reading statuses in presentation order. It returns a
// copy, so a caller sorting it cannot reorder them for everyone.
func Statuses() []string { return slices.Clone(book.Statuses) }

const (
	OrderSortTitle    = index.OrderSortTitle
	OrderDateAdded    = index.OrderDateAdded
	OrderDateModified = index.OrderDateModified
	OrderRating       = index.OrderRating
	OrderPubdate      = index.OrderPubdate
)
