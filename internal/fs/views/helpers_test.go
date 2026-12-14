package views

import (
	"strconv"
	"testing"
	"time"

	go9pfs "github.com/ramblingenzyme/go9p/fs"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/registry"
	"github.com/ramblingenzyme/ebookfs/internal/testing/fstest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/libtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/util"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

var newTestFS = util.NewTestFS

func makeBook(t testing.TB, id int64, title string, authors ...string) *library.Book {
	t.Helper()
	return libtest.Book(t, libtest.Seed{ID: id, Title: title, Authors: authors})
}

func makeBookWithTags(t testing.TB, id int64, title, author string, tags ...string) *library.Book {
	t.Helper()
	return libtest.Book(t, libtest.Seed{ID: id, Title: title, Authors: []string{author}, Tags: tags})
}

func makeBookWithSubjects(t testing.TB, id int64, title, author string, subjects ...string) *library.Book {
	t.Helper()

	return libtest.Book(t, libtest.Seed{
		ID: id, Title: title, Authors: []string{author},
		Edits: library.Edits{Subjects: &subjects},
	})
}

func makeBookWithSeries(t testing.TB, id int64, title, seriesName, seriesIndex string) *library.Book {
	t.Helper()

	return libtest.Book(t, libtest.Seed{
		ID: id, Title: title, Authors: []string{"Author"},
		Edits: library.Edits{Series: &seriesName, SeriesIndex: &seriesIndex},
	})
}

// padAt builds a padWidth of exactly n digits, so a table states the width it
// means rather than a maximum that happens to produce it.
func padAt(n int) *padWidth {
	var p padWidth
	p.n.Store(int32(n))

	return &p
}

func newTestRegistry(t *testing.T) *registry.BookRegistry {
	t.Helper()
	return registry.NewBookRegistry(newTestFS(t), libtest.Open(t))
}

func removeBookFromView(t *testing.T, reg *registry.BookRegistry, view go9pfs.Dir, id int64) *book.BookDir {
	t.Helper()

	bookView, ok := view.(registry.BookView)
	if !ok {
		t.Fatalf("view %T does not implement registry.BookView", view)
	}
	// Built only to find the BookDir, so it must not go on receiving events.
	allBooks := NewAllBooksDir(reg)
	defer reg.RemoveView(allBooks)

	for _, child := range allBooks.Children() {
		var dir *book.BookDir

		switch child := child.(type) {
		case *book.BookDir:
			dir = child
		case *namedBookDir:
			dir = child.BookDir
		}

		if dir != nil && dir.Book().ID() == id {
			bookView.Remove(dir)
			return dir
		}
	}

	return nil
}

// A non-zero ttl or maxHandles starts the cleanup goroutine, hence the Close.
func newTestSearchDir(t *testing.T, ttl time.Duration, maxHandles int) (*registry.BookRegistry, *searchDir) {
	t.Helper()
	f := newTestFS(t)
	reg := registry.NewBookRegistry(f, libtest.Open(t))
	sd := NewSearchDir(f, reg, ttl, maxHandles)
	t.Cleanup(sd.Close)

	return reg, sd
}

func newTestSearchHandle(t *testing.T) (*registry.BookRegistry, *searchHandleDir) {
	t.Helper()
	reg, sd := newTestSearchDir(t, 0, 0)

	return reg, sd.allocateHandle()
}

func ctlOf(t *testing.T, handle *searchHandleDir) *searchCtlFile {
	t.Helper()
	return fstest.ChildAs[*searchCtlFile](t, handle, "ctl")
}

func hasHandleDir(sd *searchDir, id int64) bool {
	_, ok := sd.Children()[strconv.FormatInt(id, 10)]
	return ok
}
