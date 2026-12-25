package fs

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/naming"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func newBySeriesDir(src *book.Source) *groupingDir {
	return newGroupingDir(src, "/by-series", seriesKeys, seriesListing)
}

// seriesKeys is the by-series entry b belongs under, or none when the book is
// in no series.
func seriesKeys(b *library.Book) []string {
	if !b.HasSeries() {
		return nil
	}

	return nameableKeys([]string{b.SeriesName()})
}

func seriesListing(books []*library.Book) *listing {
	var largest int64

	for _, b := range books {
		if level, _, ok := seriesLevel(b.SeriesIndex()); ok {
			largest = max(largest, level)
		}
	}

	pad := padFor(largest)

	return newListing(books, func(b *library.Book) string { return seriesEntryName(b, pad) })
}

// seriesEntryName builds a book's entry name within its series, such as
// "07 - Title", or "v02 007 - Title" for a comic with a volume. The volume keeps
// issue 1 of a relaunched series apart from the first issue 1.
//
// The position is used as the book file writes it, with only its first level
// zero-padded. That is the level entries sort on, and the padding keeps "9"
// ahead of "10" in a plain lexical listing.
func seriesEntryName(b *library.Book, pad padWidth) string {
	pos := b.SeriesIndex()
	if level, rest, ok := seriesLevel(pos); ok && pad > 0 {
		pos = pad.format(level) + rest
	}

	if v := b.Fields()[string(library.FieldVolume)]; len(v) > 0 {
		pos = strings.TrimSpace(fmt.Sprintf("v%02s %s", v[0], pos))
	}

	title := naming.PathSafe(b.Title())
	if pos == "" {
		return title
	}

	return naming.PathSafe(pos) + " - " + title
}

// seriesLevel splits a series position into its first level and the rest, as
// "2.1" into 2 and ".1", or "1A" into 1 and "A". ok is false for one that does
// not start with a number, such as a comic's "Annual 1", or whose number is too
// long to pad.
func seriesLevel(s string) (level int64, rest string, ok bool) {
	rest = strings.TrimLeft(s, "0123456789")
	level, err := strconv.ParseInt(s[:len(s)-len(rest)], 10, 32)

	return level, rest, err == nil
}
