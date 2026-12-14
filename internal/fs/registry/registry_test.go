package registry

import (
	"slices"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/testing/libtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/util"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func TestLoadSameIDReusesTheBookDir(t *testing.T) {
	reg, _, get := newTestRegistry(t)
	reg.Load(get(1))
	firstDir := reg.books[1]
	reg.Load(get(1))

	if reg.books[1] != firstDir {
		t.Error("loading an existing id built a new BookDir, want the existing one reused")
	}
}

type recordingView struct {
	added   []int64
	removed []int64
}

func (v *recordingView) Add(dir *book.BookDir) {
	v.added = append(v.added, dir.Book().ID())
}

func (v *recordingView) Remove(dir *book.BookDir) {
	v.removed = append(v.removed, dir.Book().ID())
}

// newTestRegistry returns a registry with nothing loaded, over a library
// holding book 1 and book 2, and get fetches either from the library.
func newTestRegistry(t *testing.T) (*BookRegistry, *recordingView, func(int64) *library.Book) {
	t.Helper()
	lib := libtest.OpenWith(t,
		libtest.Seed{ID: 1, Title: "First", Authors: []string{"Alice"}},
		libtest.Seed{ID: 2, Title: "Second", Authors: []string{"Bob"}},
	)
	reg := NewBookRegistry(util.NewTestFS(t), lib)
	view := &recordingView{}
	reg.AddView(view)

	return reg, view, func(id int64) *library.Book { return libtest.Get(t, lib, id) }
}

func TestViewSubscription(t *testing.T) {
	t.Run("added later is replayed", func(t *testing.T) {
		reg, view, get := newTestRegistry(t)
		reg.RemoveView(view)
		reg.Load(get(1), get(2))

		lateView := &recordingView{}
		reg.AddView(lateView)

		got := slices.Clone(lateView.added)
		slices.Sort(got)

		if !slices.Equal(got, []int64{1, 2}) {
			t.Errorf("late view saw %v, want both registered books", got)
		}
	})

	t.Run("removed hears nothing", func(t *testing.T) {
		reg, view, get := newTestRegistry(t)
		reg.Load(get(1))

		reg.RemoveView(view)
		reg.Load(get(2))

		if !slices.Equal(view.added, []int64{1}) {
			t.Errorf("view saw adds %v after removal, want only [1]", view.added)
		}

		if len(view.removed) != 0 {
			t.Errorf("view saw removes %v after removal, want none", view.removed)
		}
	})

	t.Run("resync resets and replays", func(t *testing.T) {
		reg, _, get := newTestRegistry(t)
		reg.Load(get(1), get(2))

		lateView := &recordingView{}

		var resetRan bool

		reg.ResyncView(lateView, func() {
			if len(lateView.added) != 0 {
				t.Error("reset ran after books were replayed, want it first")
			}

			resetRan = true
		})

		if !resetRan {
			t.Fatal("reset callback was not called")
		}

		got := slices.Clone(lateView.added)
		slices.Sort(got)

		if !slices.Equal(got, []int64{1, 2}) {
			t.Errorf("resynced view saw %v, want both registered books", got)
		}
	})
}
