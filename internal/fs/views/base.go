package views

import (
	"slices"

	"github.com/ramblingenzyme/go9p/fs"
	"github.com/ramblingenzyme/go9p/proto"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/registry"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/util/naming"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

var (
	newStat    = vfile.NewStat
	newDirStat = vfile.NewDirStat
)

type namedBookDir struct {
	*book.BookDir
	baseStat proto.Stat
	name     func(*library.Book) string
}

// newNamedBookDir gives dir a Qid distinct from the bare BookDir's, so one book
// listed in two views is two entries. Stat overwrites the name on every call.
func newNamedBookDir(f *fs.FS, dir *book.BookDir, fn func(*library.Book) string) *namedBookDir {
	return &namedBookDir{
		BookDir:  dir,
		baseStat: *newDirStat(f, ""),
		name:     fn,
	}
}

func (n *namedBookDir) Stat() proto.Stat {
	s := n.baseStat
	s.Name = n.name(n.BookDir.Book())

	return s
}

// groupingDir is the shared base for by-x view directories. StaticDir is a
// pointer, never a value, because fs.StaticDir embeds sync.RWMutex (via its
// BaseFile). Copying a mutex after first use is undefined behaviour, and
// groupingDir is returned and embedded by value.
type groupingDir struct {
	*fs.StaticDir
	f *fs.FS
}

func newGroupingDir(f *fs.FS, name string) groupingDir {
	return groupingDir{
		StaticDir: fs.NewStaticDir(newDirStat(f, name)),
		f:         f,
	}
}

// pruneEmpty is safe to call unconditionally after removing an entry.
func (g *groupingDir) pruneEmpty(name string) {
	child, ok := g.Children()[name]
	if !ok {
		return
	}

	if dir, ok := child.(fs.Dir); ok && len(dir.Children()) == 0 {
		g.StaticDir.DeleteChild(name)
	}
}

// childDir builds the named child on first use. factory receives a stat whose
// name is already set.
func (g *groupingDir) childDir(name string, factory func(*proto.Stat) fs.FSNode) fs.FSNode {
	if child, ok := g.Children()[name]; ok {
		return child
	}

	ad := factory(newDirStat(g.f, name))
	vfile.AddChild(g.StaticDir, ad)

	return ad
}

func (g *groupingDir) removeFromChild(name string, dir *book.BookDir) {
	if child, ok := g.Children()[name]; ok {
		child.(registry.BookView).Remove(dir)
		g.pruneEmpty(name)
	}
}

// bookListFactory is the child a by-x view builds unless it needs its own
// listing, as by-series does.
func bookListFactory(s *proto.Stat) fs.FSNode { return newBookListDir(s) }

// keyedDir is a by-x view: one child per key the book yields. A view that
// files a book under something other than a key it carries embeds groupingDir
// directly instead.
type keyedDir struct {
	groupingDir
	// keys returns values verbatim. entryNames makes them safe, so a keys
	// function never sanitizes.
	keys    func(*library.Book) []string
	factory func(*proto.Stat) fs.FSNode
}

func newKeyedDir(reg *registry.BookRegistry, name string, keys func(*library.Book) []string, factory func(*proto.Stat) fs.FSNode) *keyedDir {
	d := &keyedDir{
		groupingDir: newGroupingDir(reg.FS(), name),
		keys:        keys,
		factory:     factory,
	}
	reg.AddView(d)

	return d
}

// entryNames mints every group name in every by-x view, so a key read verbatim
// from an epub cannot reach a listing as a name no 9P client can walk to.
func (d *keyedDir) entryNames(b *library.Book) []string {
	keys := d.keys(b)
	names := make([]string, len(keys))

	for i, key := range keys {
		names[i] = naming.PathSafe(key)
	}

	return names
}

// nameableKeys drops the values naming.CanName refuses, which the library
// stores as they are. Listed, each would share PathSafe's placeholder with
// every other such value, or name an entry a shell cannot. The book stays
// reachable through books/, by-id/ and search.
func nameableKeys(values []string) []string {
	keys := make([]string, 0, len(values))
	for _, v := range values {
		if naming.CanName(v) {
			keys = append(keys, v)
		}
	}

	return keys
}

func (d *keyedDir) Add(dir *book.BookDir) {
	for _, name := range d.entryNames(dir.Book()) {
		d.childDir(name, d.factory).(registry.BookView).Add(dir)
	}
}

// Unmoved holds when the book keeps its keys and each group's listing keeps
// its entry.
func (d *keyedDir) Unmoved(old, updated *library.Book) bool {
	names := d.entryNames(old)
	if !slices.Equal(names, d.entryNames(updated)) {
		return false
	}

	children := d.Children()
	for _, name := range names {
		child, ok := children[name].(interface {
			Unmoved(old, updated *library.Book) bool
		})
		if !ok || !child.Unmoved(old, updated) {
			return false
		}
	}

	return true
}

func (d *keyedDir) Remove(dir *book.BookDir) {
	for _, name := range d.entryNames(dir.Book()) {
		d.removeFromChild(name, dir)
	}
}

func NewByAuthorDir(reg *registry.BookRegistry) *keyedDir {
	return newKeyedDir(reg, "by-author", authorKeys, bookListFactory)
}

func authorKeys(b *library.Book) []string {
	authors := b.Authors()
	names := make([]string, len(authors))

	for i, a := range authors {
		names[i] = a.Name
	}

	return nameableKeys(names)
}

func NewByTagDir(reg *registry.BookRegistry) *keyedDir {
	return newKeyedDir(reg, "by-tag", tagKeys, bookListFactory)
}

func tagKeys(b *library.Book) []string { return nameableKeys(b.Tags()) }

func NewBySubjectsDir(reg *registry.BookRegistry) *keyedDir {
	return newKeyedDir(reg, "by-subjects", subjectKeys, bookListFactory)
}

func subjectKeys(b *library.Book) []string { return nameableKeys(b.Subjects()) }

func NewByStatusDir(reg *registry.BookRegistry) *keyedDir {
	return newKeyedDir(reg, "by-status", statusKeys, bookListFactory)
}

// statusKeys is the one by-status entry b belongs under. Status is drawn from a
// fixed vocabulary, so it needs no name mapping.
func statusKeys(b *library.Book) []string { return []string{b.Status()} }
