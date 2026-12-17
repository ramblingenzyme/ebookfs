package views

import (
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ramblingenzyme/go9p/fs"

	"github.com/ramblingenzyme/ebookfs/internal/fs/registry"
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
			a.executeSearch(library.Query{}, "")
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
			a.executeSearch(library.Query{}, "")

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
	f, _ := fs.NewFS("glenda", "glenda", 0o555, fs.IgnorePermissions())
	d := NewSearchDir(f, registry.NewBookRegistry(f, noLibrary{}), ttl, maxHandles)
	t.Cleanup(d.Close)

	return d
}

func wantHandles(t *testing.T, d *searchDir, want ...*searchHandleDir) {
	t.Helper()

	d.mu.Lock()
	got := slices.Sorted(maps.Keys(d.handles))
	d.mu.Unlock()

	var ids []int64
	for _, h := range want {
		ids = append(ids, h.id)
	}

	if !slices.Equal(got, ids) {
		t.Errorf("live handles %v, want %v", got, ids)
	}
}

type noLibrary struct{}

func (noLibrary) Content(int64) (library.Reader, error)            { return nil, nil }
func (noLibrary) Edit(int64, library.Edits) (*library.Book, error) { return nil, nil }

func TestCloneFileLifecycle(t *testing.T) {
	d := newSearch(t, 0, 0)

	// Find the clone file.
	var clone *cloneFile

	d.mu.Lock()
	for _, child := range d.StaticDir.Children() {
		if cf, ok := child.(*cloneFile); ok {
			clone = cf
			break
		}
	}
	d.mu.Unlock()

	if clone == nil {
		t.Fatal("no cloneFile in search dir")
	}

	// Open allocates a slot.
	err := clone.Open(1, 0)
	if err != nil {
		t.Fatal(err)
	}

	// First read allocates a handle.
	data, err := clone.Read(1, 0, 100)
	if err != nil {
		t.Fatal(err)
	}

	if len(data) == 0 {
		t.Error("empty read")
	}

	// Second read returns same content.
	data2, _ := clone.Read(1, 0, 100)
	if string(data) != string(data2) {
		t.Error("handle changed between reads")
	}

	// Close forgets the fid.
	err = clone.Close(1)
	if err != nil {
		t.Fatal(err)
	}

	// Read after close errors.
	_, err = clone.Read(1, 0, 100)
	if err == nil {
		t.Error("read after close should fail")
	}
}

func TestCloneFileMultipleFids(t *testing.T) {
	d := newSearch(t, 0, 0)

	var clone *cloneFile

	d.mu.Lock()
	for _, child := range d.StaticDir.Children() {
		if cf, ok := child.(*cloneFile); ok {
			clone = cf
			break
		}
	}
	d.mu.Unlock()

	if err := clone.Open(1, 0); err != nil {
		t.Fatal(err)
	}

	if err := clone.Open(2, 0); err != nil {
		t.Fatal(err)
	}

	d1, _ := clone.Read(1, 0, 100)
	d2, _ := clone.Read(2, 0, 100)

	if string(d1) == string(d2) {
		t.Error("different fids should get different handles")
	}
}
