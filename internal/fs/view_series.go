package fs

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ramblingenzyme/go9p/fs"
	"github.com/ramblingenzyme/go9p/proto"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/registry"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/naming"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// seriesEntryName builds a book's entry name within its series, such as
// "07 - Title", or "v02 007 - Title" for a comic with a volume. The volume keeps
// issue 1 of a relaunched series apart from the first issue 1.
//
// The position is used as the book file writes it, with only its first level
// zero-padded. That is the level entries sort on, and the padding keeps "9"
// ahead of "10" in a plain lexical listing.
func seriesEntryName(b *library.Book, pad *padWidth) string {
	pos := b.SeriesIndex()
	if level, rest, ok := seriesLevel(pos); ok && pad.padded() {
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

// seriesBookListDir lists one series' books as namedBookDir entries. Entry
// names are computed live from the book snapshot and the current pad width
// (StaticDir keys children by Stat().Name dynamically), so Add and Remove only
// maintain membership and recompute the pad. A pad flip renames every entry
// in place without rebuilding children, keeping Qids and open fids stable.
type seriesBookListDir struct {
	fs.StaticDir
	f        *fs.FS
	children map[int64]*namedBookDir
	pad      padWidth
}

// newSeriesBookListDir takes a prepared stat, matching newBookListDir, so
// groupingDir.childDir can construct it.
func newSeriesBookListDir(stat *proto.Stat, f *fs.FS) *seriesBookListDir {
	return &seriesBookListDir{
		StaticDir: *fs.NewStaticDir(stat),
		f:         f,
		children:  make(map[int64]*namedBookDir),
	}
}

func (s *seriesBookListDir) Add(dir *book.BookDir) {
	n := newNamedBookDir(s.f, dir, func(b *library.Book) string {
		return seriesEntryName(b, &s.pad)
	})
	s.children[dir.Book().ID()] = n
	vfile.AddChild(&s.StaticDir, n)
	s.repad()
}

// Unmoved holds while the position is unchanged, since it alone sets the pad.
// Stat computes the rest of the name live.
func (s *seriesBookListDir) Unmoved(old, updated *library.Book) bool {
	_, ok := s.children[old.ID()]
	return ok && old.SeriesIndex() == updated.SeriesIndex()
}

func (s *seriesBookListDir) Remove(dir *book.BookDir) {
	id := dir.Book().ID()
	n, ok := s.children[id]

	if !ok {
		return
	}
	// Delete under the entry's current live name, before repad can change it.
	s.StaticDir.DeleteChild(n.Stat().Name)
	delete(s.children, id)
	s.repad()
}

// repad recomputes the width from the members still present, so a series that
// loses its highest-numbered volume narrows again.
func (s *seriesBookListDir) repad() {
	var maxIdx int64

	for _, n := range s.children {
		if level, _, ok := seriesLevel(n.Book().SeriesIndex()); ok {
			maxIdx = max(maxIdx, level)
		}
	}

	s.pad.set(maxIdx)
}

func newBySeriesDir(reg *registry.BookRegistry) *keyedDir {
	f := reg.FS()
	// The child carries its own listing rather than the shared one, to zero-pad
	// entries by series position.
	return newKeyedDir(reg, "by-series", seriesKeys, func(s *proto.Stat) fs.FSNode {
		return newSeriesBookListDir(s, f)
	})
}

// seriesKeys is the by-series entry b belongs under, or none when the book is
// in no series.
func seriesKeys(b *library.Book) []string {
	if !b.HasSeries() {
		return nil
	}

	return nameableKeys([]string{b.SeriesName()})
}
