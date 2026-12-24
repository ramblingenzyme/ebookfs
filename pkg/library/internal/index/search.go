package index

import (
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

func (idx *Index) Search(q Query) ([]*book.Book, error) {
	bq := &bookQuery{order: orderClause(q.Order), limit: q.Limit}

	for _, f := range q.filters() {
		f.where(bq)
	}

	return idx.queryBooks(bq)
}

// Every ordering here is total, so a Limit cannot slice an arbitrary subset of
// tied rows. The date orders break the tie on id descending, since they are
// RFC3339 to the second and two books added in one second still read newest
// first. Rating and pubdate break it alphabetically.
//
// An unrecognised Order sorts by title rather than failing.
func orderClause(o Order) string {
	// sort_title is NULL for most books. Its only source is the EPUB 3 file-as
	// refine, EPUB 2 has no equivalent, and editing a title clears it. Ordering
	// on the bare column would put all of those in one NULL tie and list them
	// by id.
	const byTitle = "COALESCE(b.sort_title, b.title), b.id"

	switch o {
	case OrderDateAdded:
		return "b.date_added DESC, b.id DESC"
	case OrderDateModified:
		return "b.date_modified DESC, b.id DESC"
	case OrderRating:
		return "b.rating DESC, " + byTitle
	case OrderPubdate:
		return "b.pubdate DESC, " + byTitle
	default:
		return byTitle
	}
}

// Exists reports whether a book with this formats.Format.Identity is held.
func (idx *Index) Exists(identity string) (bool, error) {
	return idx.queries.IdentityExists(idx.ctx, identity)
}
