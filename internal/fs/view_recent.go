package fs

import (
	"cmp"
	"slices"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// recentLimit is how many books recent/ shows, newest first.
const recentLimit = 5

func newRecentDir(src *book.Source) *listingDir {
	return newListingDir(src, "/recent", func(books []*library.Book) *listing {
		newest := slices.SortedFunc(slices.Values(books), func(a, b *library.Book) int {
			return cmp.Or(b.DateAdded().Compare(a.DateAdded()), cmp.Compare(b.ID(), a.ID()))
		})

		return titleListing(newest[:min(recentLimit, len(newest))])
	})
}
