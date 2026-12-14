// One table over every by-x view. They differ only in which book property keys
// a group and whether a book can key into more than one, so the rules they
// share are asserted once here rather than copied into each view's file. A new
// view joins groupingViews.
//
// The rules: a book creates its group, distinct keys make distinct groups, one
// key gathers several books, the last book out prunes the group, removing one
// book leaves the rest, re-keying moves the book, a multi-key book joins every
// group it keys into, and a keyless book joins and leaves nothing.
//
// Behaviour particular to one view stays in that view's paired test file.

package views

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ramblingenzyme/go9p/fs"

	"github.com/ramblingenzyme/ebookfs/internal/fs/registry"
	"github.com/ramblingenzyme/ebookfs/internal/testing/fstest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/libtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// groupingView is one by-x view, described well enough to drive the table
// above against it.
type groupingView struct {
	name   string
	newDir func(*registry.BookRegistry) fs.Dir
	// withKeys is never handed more than one key for a single-valued property.
	withKeys func(t testing.TB, id int64, title string, keys ...string) *library.Book
	// keyless is nil for a property every book carries.
	keyless func(t testing.TB, id int64, title string) *library.Book
	// entryName is nil when a book appears under its title unchanged.
	entryName func(id int64, title string) string
	// multiKey reports whether the property can hold more than one value.
	multiKey bool
	// keys are the two values the table files books under, when "alpha" and
	// "beta" are not values the library accepts.
	keys [2]string
}

var groupingViews = []groupingView{
	{
		name:     "by-author",
		newDir:   func(reg *registry.BookRegistry) fs.Dir { return NewByAuthorDir(reg) },
		withKeys: makeBook,
		// The library skips an epub with no author, so there is no keyless case.
		multiKey: true,
	},
	{
		name:   "by-series",
		newDir: func(reg *registry.BookRegistry) fs.Dir { return NewBySeriesDir(reg) },
		withKeys: func(t testing.TB, id int64, title string, keys ...string) *library.Book {
			return makeBookWithSeries(t, id, title, keys[0], strconv.FormatInt(id, 10))
		},
		keyless: func(t testing.TB, id int64, title string) *library.Book { return makeBook(t, id, title, "Author") },
		// Series entries lead with the index so a plain readdir reads in order.
		entryName: func(id int64, title string) string { return fmt.Sprintf("%d - %s", id, title) },
	},
	{
		name:   "by-tag",
		newDir: func(reg *registry.BookRegistry) fs.Dir { return NewByTagDir(reg) },
		withKeys: func(t testing.TB, id int64, title string, keys ...string) *library.Book {
			return makeBookWithTags(t, id, title, "Author", keys...)
		},
		keyless: func(t testing.TB, id int64, title string) *library.Book {
			return makeBookWithTags(t, id, title, "Author")
		},
		multiKey: true,
	},
	{
		name:   "by-subjects",
		newDir: func(reg *registry.BookRegistry) fs.Dir { return NewBySubjectsDir(reg) },
		withKeys: func(t testing.TB, id int64, title string, keys ...string) *library.Book {
			return makeBookWithSubjects(t, id, title, "Author", keys...)
		},
		keyless: func(t testing.TB, id int64, title string) *library.Book {
			return makeBookWithSubjects(t, id, title, "Author")
		},
		multiKey: true,
	},
	{
		name:   "by-status",
		newDir: func(reg *registry.BookRegistry) fs.Dir { return NewByStatusDir(reg) },
		withKeys: func(t testing.TB, id int64, title string, keys ...string) *library.Book {
			return libtest.Book(t, libtest.Seed{
				ID: id, Title: title, Authors: []string{"Author"},
				Edits: library.Edits{Status: &keys[0]},
			})
		},
		// Every book carries a status, so there is no keyless case.
		keys: [2]string{library.StatusReading, library.StatusRead},
	},
}

// A group directory name cannot contain a path separator. Author, series and
// tag values reach these views verbatim, so a '/' in one arrives intact, and an
// entry carrying it is one a 9P client can never walk to, which hides every
// book filed under it. keyedDir.entryNames is the single place that guards it.
func TestGroupNamesAreOneComponent(t *testing.T) {
	for _, v := range groupingViews {
		// Statuses are a fixed set, so none carries a '/'.
		if v.name == "by-status" {
			continue
		}

		t.Run(v.name, func(t *testing.T) {
			reg := newTestRegistry(t)
			d := v.newDir(reg)
			reg.Load(v.withKeys(t, 1, "Title", "either/or"))

			names := fstest.ChildNames(d)
			if len(names) != 1 {
				t.Fatalf("groups = %v, want one", names)
			}

			if strings.Contains(names[0], "/") {
				t.Errorf("group name = %q, want no path separator", names[0])
			}

			// Remove has to mint the same name or the group is orphaned.
			removeBookFromView(t, reg, d, 1)
			fstest.ChildCount(t, d, 0)
		})
	}
}

// A value that names nothing would share naming.PathSafe's placeholder with
// every other such value, and one with a control character is an entry a
// shell cannot name. The library stores both, so the view skips them, and a
// book keyed only by one joins no group. Only tags carry a control character,
// from a hand-edited meta.toml, since parsing an epub folds one to a space.
func TestGroupsSkipKeysThatCannotNameADirectory(t *testing.T) {
	for _, v := range groupingViews {
		// Statuses are a fixed vocabulary.
		if v.name == "by-status" {
			continue
		}

		t.Run(v.name, func(t *testing.T) {
			reg := newTestRegistry(t)
			d := v.newDir(reg)

			var want []string

			if v.multiKey {
				keys := []string{"...", "kept"}
				if v.name == "by-tag" {
					keys = append(keys, "sci\nfi")
				}

				reg.Load(v.withKeys(t, 1, "Title", keys...))

				want = []string{"kept"}
			} else {
				reg.Load(v.withKeys(t, 1, "Title", "..."))
			}

			if names := fstest.ChildNames(d); !slices.Equal(names, want) {
				t.Errorf("groups = %q, want %q", names, want)
			}
		})
	}
}

func TestGroupingViews(t *testing.T) {
	for _, v := range groupingViews {
		t.Run(v.name, func(t *testing.T) {
			alpha, beta := v.twoKeys()

			setup := func(t *testing.T) (*registry.BookRegistry, fs.Dir) {
				t.Helper()
				reg := newTestRegistry(t)

				return reg, v.newDir(reg)
			}

			t.Run("a book creates its group", func(t *testing.T) {
				reg, d := setup(t)
				reg.Load(v.withKeys(t, 1, "My Book", alpha))

				wantGroup(t, d, alpha, v.entry(1, "My Book"))
			})

			t.Run("distinct keys make distinct groups", func(t *testing.T) {
				reg, d := setup(t)
				reg.Load(v.withKeys(t, 1, "First", alpha))
				reg.Load(v.withKeys(t, 2, "Second", beta))

				wantGroup(t, d, alpha, v.entry(1, "First"))
				wantGroup(t, d, beta, v.entry(2, "Second"))
			})

			t.Run("one key gathers several books", func(t *testing.T) {
				reg, d := setup(t)
				reg.Load(v.withKeys(t, 1, "Book A", alpha))
				reg.Load(v.withKeys(t, 2, "Book B", alpha))

				wantGroup(t, d, alpha, v.entry(1, "Book A"), v.entry(2, "Book B"))
			})

			t.Run("the last book out prunes the group", func(t *testing.T) {
				reg, d := setup(t)
				reg.Load(v.withKeys(t, 1, "Only Book", alpha))
				removeBookFromView(t, reg, d, 1)

				if _, ok := groupEntries(t, d, alpha); ok {
					t.Errorf("alpha group outlived its last book; view holds %v", fstest.ChildNames(d))
				}
			})

			t.Run("removing one book leaves the rest", func(t *testing.T) {
				reg, d := setup(t)
				reg.Load(v.withKeys(t, 1, "Keep", alpha))
				reg.Load(v.withKeys(t, 2, "Remove", alpha))
				removeBookFromView(t, reg, d, 2)

				wantGroup(t, d, alpha, v.entry(1, "Keep"))
			})

			t.Run("re-keying moves the book", func(t *testing.T) {
				reg, d := setup(t)
				reg.Load(v.withKeys(t, 1, "Moved", alpha))
				// The view sees the old and new snapshot around Remove/Add.
				dir := removeBookFromView(t, reg, d, 1)
				dir.SetSnapshot(v.withKeys(t, 1, "Moved", beta))
				d.(registry.BookView).Add(dir)

				if _, ok := groupEntries(t, d, alpha); ok {
					t.Errorf("alpha group outlived the re-key; view holds %v", fstest.ChildNames(d))
				}

				wantGroup(t, d, beta, v.entry(1, "Moved"))
			})

			if v.multiKey {
				t.Run("a book joins every group it keys into", func(t *testing.T) {
					reg, d := setup(t)
					reg.Load(v.withKeys(t, 1, "Joint Work", alpha, beta))

					wantGroup(t, d, alpha, v.entry(1, "Joint Work"))
					wantGroup(t, d, beta, v.entry(1, "Joint Work"))
				})
			}

			if v.keyless != nil {
				t.Run("a book with no key joins nothing", func(t *testing.T) {
					reg, d := setup(t)
					reg.Load(v.keyless(t, 1, "Unfiled"))

					fstest.ChildCount(t, d, 0)
				})

				t.Run("removing a book with no key is a no-op", func(t *testing.T) {
					reg, d := setup(t)
					reg.Load(v.keyless(t, 1, "Unfiled"))
					removeBookFromView(t, reg, d, 1)
				})
			}
		})
	}
}

func (v groupingView) twoKeys() (string, string) {
	if v.keys == [2]string{} {
		return "alpha", "beta"
	}

	return v.keys[0], v.keys[1]
}

func (v groupingView) entry(id int64, title string) string {
	if v.entryName == nil {
		return title
	}

	return v.entryName(id, title)
}

func groupEntries(t *testing.T, d fs.Dir, key string) ([]string, bool) {
	t.Helper()

	child, ok := d.Children()[key]
	if !ok {
		return nil, false
	}

	group, ok := child.(fs.Dir)
	if !ok {
		t.Fatalf("group %q is a %T, want a directory", key, child)
	}

	return fstest.ChildNames(group), true
}

// wantGroup checks the key's group lists exactly want, in any order.
func wantGroup(t *testing.T, d fs.Dir, key string, want ...string) {
	t.Helper()
	got, ok := groupEntries(t, d, key)
	if !ok {
		t.Fatalf("no %q group; view holds %v", key, fstest.ChildNames(d))
	}

	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("%s group = %v, want %v", key, got, want)
	}
}
