package index

import (
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/index/dbsqlc"
)

// ponytail: each load binds one SQLite variable per id, so hydrating more than
// 32,766 books fails with "too many SQL variables" and the server will not
// start. Hydrate in chunks, or join against the outer query, once a library
// nears that size.
func (idx *Index) hydrateBooks(books []*book.Book) error {
	ids := make([]int64, len(books))
	for i, b := range books {
		ids[i] = b.Meta.ID
	}

	authors, err := idx.loadAuthors(ids)
	if err != nil {
		return err
	}

	identifiers, err := idx.loadIdentifiers(ids)
	if err != nil {
		return err
	}

	contributors, err := idx.loadContributors(ids)
	if err != nil {
		return err
	}

	fields, err := idx.loadFields(ids)
	if err != nil {
		return err
	}

	for _, b := range books {
		b.Authors = orEmpty(authors[b.Meta.ID])

		if m := identifiers[b.Meta.ID]; m != nil {
			b.Identifiers = m
		} else {
			b.Identifiers = make(map[string]string)
		}

		b.Contributors = orEmpty(contributors[b.Meta.ID])
		takeBookFields(b, fields[b.Meta.ID])
	}

	return nil
}

func (idx *Index) loadAuthors(ids []int64) (map[int64][]book.Author, error) {
	rows, err := idx.queries.GetAuthorsByBookIDs(idx.ctx, ids)

	return byBook(rows, err, func(r dbsqlc.GetAuthorsByBookIDsRow) (int64, book.Author) {
		return r.BookID, book.Author{Name: r.Name, SortName: r.SortName}
	})
}

func (idx *Index) loadIdentifiers(ids []int64) (map[int64]map[string]string, error) {
	rows, err := idx.queries.GetIdentifiersByBookIDs(idx.ctx, ids)
	if err != nil {
		return nil, err
	}

	out := make(map[int64]map[string]string, len(ids))
	for _, row := range rows {
		m := out[row.BookID]
		if m == nil {
			m = make(map[string]string)
			out[row.BookID] = m
		}

		m[row.Scheme] = row.Value
	}

	return out, nil
}

func (idx *Index) loadContributors(ids []int64) (map[int64][]book.Contributor, error) {
	rows, err := idx.queries.GetContributorsByBookIDs(idx.ctx, ids)

	return byBook(rows, err, func(r dbsqlc.GetContributorsByBookIDsRow) (int64, book.Contributor) {
		return r.BookID, book.Contributor{Name: r.Name, Role: r.Role}
	})
}

func (idx *Index) loadFields(ids []int64) (map[int64]map[string][]string, error) {
	rows, err := idx.queries.GetFieldsByBookIDs(idx.ctx, ids)
	if err != nil {
		return nil, err
	}

	out := make(map[int64]map[string][]string)
	for _, row := range rows {
		m := out[row.BookID]
		if m == nil {
			m = make(map[string][]string)
			out[row.BookID] = m
		}

		m[row.Name] = append(m[row.Name], row.Value)
	}

	return out, nil
}

// byBook groups rows by book id, keeping their SQL order within each book. The
// loaders differ only in their generated row type, which the type parameter
// erases, as in facets.
func byBook[R, V any](rows []R, err error, split func(R) (int64, V)) (map[int64][]V, error) {
	if err != nil {
		return nil, err
	}

	out := make(map[int64][]V)

	for _, r := range rows {
		id, v := split(r)
		out[id] = append(out[id], v)
	}

	return out, nil
}

// orEmpty returns s, or an empty slice for nil.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}

	return s
}
