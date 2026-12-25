package fs

import (
	"fmt"
	"strings"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type statsReader interface {
	Stats() (*library.Stats, error)
}

func newStatsFile(lib statsReader) *vfile.Generated {
	return vfile.NewGenerated("stats", func() ([]byte, error) {
		s, err := lib.Stats()
		if err != nil {
			return nil, err
		}

		return []byte(formatStats(s)), nil
	})
}

// formatStats renders s as newline-separated "key: value" lines, matching the
// plain-text convention every other field file in the tree uses. Timestamps
// print empty when zero (an empty library has no last-added/last-modified).
func formatStats(s *library.Stats) string {
	var b strings.Builder
	fmt.Fprintf(&b, "books: %d\n", s.Books)
	fmt.Fprintf(&b, "authors: %d\n", s.Authors)
	fmt.Fprintf(&b, "series: %d\n", s.Series)
	fmt.Fprintf(&b, "tags: %d\n", s.Tags)
	fmt.Fprintf(&b, "total-size: %d\n", s.TotalSize)
	fmt.Fprintf(&b, "last-added: %s\n", formatTime(s.LastAdded))
	fmt.Fprintf(&b, "last-modified: %s\n", formatTime(s.LastModified))

	return b.String()
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return t.UTC().Format(time.RFC3339)
}
