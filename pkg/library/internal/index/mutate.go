package index

import (
	"database/sql"
	"iter"
	"maps"
	"slices"
	"time"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/index/dbsqlc"
)

// toUnixNano stores the zero time as 0, handled explicitly because
// time.Time{}.UnixNano() is a large negative number. A real file dated 0
// implies a broken clock, so the collision is ignored.
func toUnixNano(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}

	return t.UnixNano()
}

func fromUnixNano(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}

	return time.Unix(0, n)
}

func toNullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

// insertBook fails on an id conflict, and is what Rebuild uses. It skips the
// orphan sweep, since Rebuild empties every table first, so nothing can be
// orphaned and sweeping per book would run a growing anti-join scan N times
// for no effect.
func (idx *Index) insertBook(q *dbsqlc.Queries, b *book.Book, identity string, mt book.PathInfo) error {
	return idx.writeBook(q, b, func() error { return q.InsertBook(idx.ctx, bookParams(b, identity, mt)) })
}

// putBook inserts or replaces b; insertBook says why Rebuild uses that one.
func (idx *Index) putBook(q *dbsqlc.Queries, b *book.Book, identity string, mt book.PathInfo) error {
	// The two generated param types are field-identical, so the row is built once
	// and converted. A regenerate that makes them diverge fails to compile here
	// rather than letting the two writers drift apart.
	upsert := func() error { return q.UpsertBook(idx.ctx, dbsqlc.UpsertBookParams(bookParams(b, identity, mt))) }
	if err := idx.writeBook(q, b, upsert); err != nil {
		return err
	}
	// Replacing a book can strand its former series.
	return q.DeleteOrphanedSeries(idx.ctx)
}

// writeBook writes b's books row with writeRow, then the rows that hang off it.
// The series row comes first, since the books row looks its id up by name.
func (idx *Index) writeBook(q *dbsqlc.Queries, b *book.Book, writeRow func() error) error {
	if b.Series != nil {
		if err := q.InsertSeries(idx.ctx, b.Series.Name); err != nil {
			return err
		}
	}

	if err := writeRow(); err != nil {
		return err
	}

	return idx.putRelations(q, b)
}

// bookParams is the index row for b. It names the series rather than giving
// its id, which the insert looks up.
func bookParams(b *book.Book, identity string, mt book.PathInfo) dbsqlc.InsertBookParams {
	var seriesName, seriesIndex sql.NullString
	if b.Series != nil {
		seriesName = sql.NullString{String: b.Series.Name, Valid: true}
		seriesIndex = sql.NullString{String: b.Series.Index, Valid: true}
	}

	return dbsqlc.InsertBookParams{
		ID:           b.Meta.ID,
		Title:        b.Title,
		SortTitle:    toNullString(b.SortTitle),
		Pubdate:      toNullString(b.Pubdate),
		Description:  b.Description,
		Language:     b.Language,
		Publisher:    b.Publisher,
		FilePath:     b.Path,
		Format:       string(b.Format),
		Identity:     identity,
		Status:       b.Meta.Status,
		Rating:       b.Meta.Rating,
		DateAdded:    b.Meta.DateAdded.UTC().Format(time.RFC3339),
		DateModified: b.Meta.DateModified.UTC().Format(time.RFC3339),
		SeriesName:   seriesName,
		SeriesIndex:  seriesIndex,
		FileSize:     mt.Size,
		FileMtime:    toUnixNano(mt.Mtime),
		MetaMtime:    toUnixNano(mt.MetaMtime),
		MetaSize:     mt.MetaSize,
	}
}

// putRelations replaces the book's rows in every table keyed by book. It
// sweeps no orphans; its callers decide whether one can be stranded.
func (idx *Index) putRelations(q *dbsqlc.Queries, b *book.Book) error {
	if err := idx.replaceAuthors(q, b.Meta.ID, b.Authors); err != nil {
		return err
	}

	if err := idx.replaceIdentifiers(q, b.Meta.ID, b.Identifiers); err != nil {
		return err
	}

	if err := idx.replaceContributors(q, b.Meta.ID, b.Contributors); err != nil {
		return err
	}

	fields, err := storedFields(b)
	if err != nil {
		return err
	}

	return idx.replaceFields(q, b.Meta.ID, fields)
}

func (idx *Index) replaceAuthors(q *dbsqlc.Queries, bookID int64, authors []book.Author) error {
	return replaceRows(func() error { return q.DeleteBookAuthors(idx.ctx, bookID) }, slices.All(authors),
		func(i int, a book.Author) error {
			return q.InsertBookAuthor(idx.ctx, dbsqlc.InsertBookAuthorParams{
				BookID: bookID, Position: int64(i), Name: a.Name, SortName: a.SortName,
			})
		})
}

func (idx *Index) replaceIdentifiers(q *dbsqlc.Queries, bookID int64, identifiers map[string]string) error {
	return replaceRows(func() error { return q.DeleteBookIdentifiers(idx.ctx, bookID) }, maps.All(identifiers),
		func(scheme, value string) error {
			return q.InsertIdentifier(idx.ctx, dbsqlc.InsertIdentifierParams{BookID: bookID, Scheme: scheme, Value: value})
		})
}

func (idx *Index) replaceContributors(q *dbsqlc.Queries, bookID int64, contributors []book.Contributor) error {
	return replaceRows(func() error { return q.DeleteBookContributors(idx.ctx, bookID) }, slices.All(contributors),
		func(i int, c book.Contributor) error {
			return q.InsertBookContributor(idx.ctx, dbsqlc.InsertBookContributorParams{
				BookID: bookID, Position: int64(i), Name: c.Name, Role: c.Role,
			})
		})
}

// replaceFields positions each name's values from 0.
func (idx *Index) replaceFields(q *dbsqlc.Queries, bookID int64, fields map[string][]string) error {
	return replaceRows(func() error { return q.DeleteBookFields(idx.ctx, bookID) }, maps.All(fields),
		func(name string, values []string) error {
			for i, v := range values {
				if err := q.InsertBookField(idx.ctx, dbsqlc.InsertBookFieldParams{
					BookID: bookID, Name: name, Position: int64(i), Value: v,
				}); err != nil {
					return err
				}
			}

			return nil
		})
}

// replaceRows deletes a book's rows in one table and inserts rows in their
// place. Deleting first is what lets positions be UNIQUE: no insert can meet a
// row it replaces.
func replaceRows[K, V any](unlink func() error, rows iter.Seq2[K, V], insert func(K, V) error) error {
	if err := unlink(); err != nil {
		return err
	}

	for k, v := range rows {
		if err := insert(k, v); err != nil {
			return err
		}
	}

	return nil
}

func (idx *Index) deleteBook(q *dbsqlc.Queries, id int64) error {
	// The schema cascades the book's own rows, so only its series can be left
	// with no book.
	if err := q.DeleteBook(idx.ctx, id); err != nil {
		return err
	}

	return q.DeleteOrphanedSeries(idx.ctx)
}
