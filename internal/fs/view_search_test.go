package fs

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// Expiry depends on elapsed time, so it is tested here under synctest's fake
// clock. Over 9P it could only be watched by waiting.
func TestSearchHandleExpiry(t *testing.T) {
	t.Run("idle exactly the TTL survives, past it is reclaimed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d := newSearch(t, time.Minute, 0)
			a := d.allocateHandle()

			time.Sleep(time.Minute)

			b := d.allocateHandle()
			wantHandles(t, d, a, b)

			time.Sleep(time.Nanosecond)

			c := d.allocateHandle()
			wantHandles(t, d, b, c)
		})
	})

	t.Run("idle time counts from the last query", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d := newSearch(t, time.Minute, 0)
			a := d.allocateHandle()

			time.Sleep(50 * time.Second)
			a.setQuery(library.Query{}, "")
			time.Sleep(50 * time.Second)

			b := d.allocateHandle()
			wantHandles(t, d, a, b)

			time.Sleep(11 * time.Second)

			c := d.allocateHandle()
			wantHandles(t, d, b, c)
		})
	})

	t.Run("the sweep reclaims without an allocation", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d := newSearch(t, time.Minute, 0)
			d.allocateHandle()

			time.Sleep(6 * time.Minute)
			synctest.Wait()
			wantHandles(t, d)
		})
	})

	t.Run("max_handles evicts the least recently queried", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d := newSearch(t, 0, 2)
			a := d.allocateHandle()

			time.Sleep(time.Second)
			d.allocateHandle()

			time.Sleep(time.Second)
			a.setQuery(library.Query{}, "")

			time.Sleep(time.Second)

			c := d.allocateHandle()
			wantHandles(t, d, a, c)
		})
	})

	t.Run("a zero TTL never expires", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d := newSearch(t, 0, 0)
			a := d.allocateHandle()

			time.Sleep(1000 * time.Hour)

			b := d.allocateHandle()
			wantHandles(t, d, a, b)
		})
	})
}

func newSearch(t *testing.T, ttl time.Duration, maxHandles int) *searchDir {
	d := newSearchDir(nil, nil, ttl, maxHandles)
	t.Cleanup(d.Close)

	return d
}

func wantHandles(t *testing.T, d *searchDir, want ...*searchHandle) {
	t.Helper()

	nodes, _ := d.List()

	var got []*searchHandle

	for _, n := range nodes {
		if h, ok := n.(*searchHandle); ok {
			got = append(got, h)
		}
	}

	slices.SortFunc(got, func(a, b *searchHandle) int { return strings.Compare(a.Name(), b.Name()) })

	if !slices.Equal(got, want) {
		t.Errorf("live handles %v, want %v", got, want)
	}
}

// An open that is never read is how 9pfuse answers access(2).
func TestCloneAllocatesOnFirstRead(t *testing.T) {
	d := newSearch(t, 0, 0)
	clone := newCloneFile(d)

	_, err := clone.Stat()
	epubtest.Must(t, err)

	unread, err := clone.Open(plan9.OREAD)
	epubtest.Must(t, err)
	epubtest.Must(t, unread.Close())
	wantHandles(t, d)

	for _, want := range []string{"1\n", "2\n"} {
		h, err := clone.Open(plan9.OREAD)
		epubtest.Must(t, err)

		for range 2 {
			p := make([]byte, 10)
			if n, _ := h.ReadAt(p, 0); string(p[:n]) != want {
				t.Errorf("read %q, want %q", p[:n], want)
			}
		}
	}
}
