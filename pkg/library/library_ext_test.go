package library_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// Shutdown and t.Cleanup both close, so a second close must succeed.
func TestCloseMultiple(t *testing.T) {
	lib := openTestLibrary(t)

	if err := lib.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}

	if err := lib.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

// Search returns the path relative to the store root, and every consumer joins
// it to the root. An empty or absolute path would leave the result unopenable.
func TestSearchReturnsARootRelativePath(t *testing.T) {
	cfg := testConfig(t)
	lib := openLib(t, cfg)
	want := ingestTestEpub(t, lib, buildTestEpub(t, "Findable", "Alice"))
	ingestTestEpub(t, lib, buildTestEpub(t, "Unrelated", "Bob"))

	got, err := lib.Search(library.Query{Titles: library.TitleFilter{Terms: []string{"Findable"}}})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	if len(got) != 1 {
		t.Fatalf("Search returned %d books, want just the matching one", len(got))
	}

	if got[0].ID() != want.ID() {
		t.Errorf("id = %d, want %d", got[0].ID(), want.ID())
	}

	if got[0].Path() == "" {
		t.Fatal("Path is empty — the result carries no path, so nothing can open it")
	}

	if filepath.IsAbs(got[0].Path()) {
		t.Errorf("Path = %q, want a relative path", got[0].Path())
	}

	absPath := filepath.Join(cfg.Root, got[0].Path())
	if _, err := os.Stat(absPath); err != nil {
		t.Errorf("Path %q does not resolve: %v", got[0].Path(), err)
	}
}

// Regression: a book filed before FAT sanitization has a ':' in its epub name,
// under a directory Layout still produces. A status-only edit must rename it in
// place, not fail on "destination already exists".
func TestEditSelfHealsLegacyUnsanitizedFilename(t *testing.T) {
	cfg := testConfig(t)
	lib := openLib(t, cfg)
	title := "Some Title: With Colon"
	book := ingestTestEpub(t, lib, buildTestEpub(t, title))
	id := book.ID()

	// Rename the on-disk epub to a name Layout would no longer produce, then
	// reindex so the index records the manual rename.
	root := cfg.Root
	dir := filepath.Join(root, filepath.Dir(book.Path()))
	absEpub := filepath.Join(root, book.Path())
	legacyName := "Some Title: With Colon - Alice.epub"

	if err := os.Rename(absEpub, filepath.Join(dir, legacyName)); err != nil {
		t.Fatal(err)
	}

	if err := lib.Reindex(); err != nil {
		t.Fatalf("Reindex: %v", err)
	}

	// An unrelated field, so Layout keeps the directory.
	status := "reading"

	updated, err := lib.Edit(id, library.Edits{Status: &status})
	if err != nil {
		t.Fatalf("Edit: %v (same-directory Move must not fail)", err)
	}

	if updated.Status() != status {
		t.Errorf("status = %q, want %q", updated.Status(), status)
	}

	if strings.Contains(filepath.Base(updated.Path()), ":") {
		t.Errorf("filename not sanitized after edit: %q", filepath.Base(updated.Path()))
	}

	if _, err := os.Stat(filepath.Join(root, updated.Path())); err != nil {
		t.Errorf("updated Path does not exist: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, legacyName)); !os.IsNotExist(err) {
		t.Errorf("legacy filename still present after self-heal")
	}

	// The bug failed every later edit too.
	status2 := "read"
	if _, err := lib.Edit(id, library.Edits{Status: &status2}); err != nil {
		t.Fatalf("second Edit: %v", err)
	}
}

func TestDeleteRemovesBook(t *testing.T) {
	cfg := testConfig(t)
	lib := openLib(t, cfg)
	book := ingestTestEpub(t, lib, buildTestEpub(t, "To Delete"))
	id := book.ID()
	dir := filepath.Join(cfg.Root, filepath.Dir(book.Path()))

	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("book directory missing before delete: %v", err)
	}

	if err := lib.Delete(id); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	results, err := lib.Search(library.Query{IDs: []int64{id}})
	if err != nil {
		t.Fatalf("Query after delete: %v", err)
	}

	if len(results) != 0 {
		t.Errorf("Query returned %d results after delete, want 0", len(results))
	}

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("book directory should be removed after delete, stat err = %v", err)
	}
}

// BookDir reads a *Book from many goroutines without a lock, so the library
// must never mutate one it handed out.
func TestSearchSnapshotsAreImmutable(t *testing.T) {
	lib := openTestLibrary(t)
	b := ingestTestEpub(t, lib, buildTestEpub(t, "Before", "Alice"))

	if _, err := lib.Edit(b.ID(), library.Edits{
		Tags:        &[]string{"kept"},
		Series:      new("Saga"),
		SeriesIndex: new("1"),
	}); err != nil {
		t.Fatalf("Edit tags and series: %v", err)
	}

	got, err := lib.Search(library.Query{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	held := got[0]

	if _, err := lib.Edit(held.ID(), library.Edits{Title: new("After")}); err != nil {
		t.Fatalf("Edit: %v", err)
	}

	if held.Title() != "Before" {
		t.Errorf("the held snapshot changed to %q; the library mutated a Book it had handed out", held.Title())
	}

	// The getters copy too, so a caller cannot reach back through one.
	authors := held.Authors()
	authors[0].Name = "Mallory"

	if held.Authors()[0].Name != "Alice" {
		t.Error("Authors() handed out the book's own slice; mutating it changed the snapshot")
	}

	tags := held.Tags()
	tags[0] = "injected"

	if held.Tags()[0] != "kept" {
		t.Error("Tags() handed out the book's own slice; mutating it changed the snapshot")
	}

	// Series is a pointer, so its getter must copy the value. SortTitle is here
	// because nothing else reaches it.
	_ = held.SortTitle()
	s := held.Series()

	if s == nil {
		t.Fatal("Series() = nil, want the series set before the search")
	}

	s.Name = "Injected"
	if held.Series().Name != "Saga" {
		t.Error("Series() handed out the book's own SeriesRef; mutating it changed the snapshot")
	}
}

// A rebuild reads meta.toml and the epub, so the index alone cannot show these
// fields were written. The bib fields go into the epub, and the rest into
// meta.toml. The title edit moves the book, so the sidecar has to land in the
// new directory.
func TestEditsSurviveARebuild(t *testing.T) {
	lib := openTestLibrary(t)
	b := ingestTestEpub(t, lib, buildTestEpub(t, "Before", "Alice"))

	tags := []string{"classic", "sf"}
	subjects := []string{"Deserts", "Fiction"}
	contributors := []library.Contributor{{Name: "John Schoenherr", Role: "ill"}}

	if _, err := lib.Edit(b.ID(), library.Edits{
		Title:        new("After"),
		Publisher:    new("Chilton"),
		Rights:       new("All rights reserved"),
		Subjects:     &subjects,
		Contributors: &contributors,
		Status:       new("reading"),
		Rating:       new(4.0),
		Tags:         &tags,
	}); err != nil {
		t.Fatalf("Edit: %v", err)
	}

	if err := lib.Reindex(); err != nil {
		t.Fatalf("Reindex: %v", err)
	}

	got, err := lib.Get(b.ID())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if got.Title() != "After" || got.Publisher() != "Chilton" || got.Rights() != "All rights reserved" {
		t.Errorf("after rebuild: title %q, publisher %q, rights %q", got.Title(), got.Publisher(), got.Rights())
	}

	if !slices.Equal(got.Subjects(), subjects) || !slices.Equal(got.Contributors(), contributors) {
		t.Errorf("after rebuild: subjects %v, contributors %+v; want %v, %+v",
			got.Subjects(), got.Contributors(), subjects, contributors)
	}

	if got.Status() != "reading" || got.Rating() != 4 || !slices.Equal(got.Tags(), tags) {
		t.Errorf("after rebuild: status %q, rating %v, tags %v; want reading, 4, %v",
			got.Status(), got.Rating(), got.Tags(), tags)
	}
}

// Regression: a title edit past NAME_MAX rewrote the epub, then failed the
// directory rename with "file name too long", leaving the index stale.
func TestEditToATitleLongerThanAFileNameMovesTheBook(t *testing.T) {
	cfg := testConfig(t)
	lib := openLib(t, cfg)
	b := ingestTestEpub(t, lib, buildTestEpub(t, "Short", "Alice"))
	long := strings.Repeat("書", 120)

	updated, err := lib.Edit(b.ID(), library.Edits{Title: &long})
	if err != nil {
		t.Fatalf("Edit: %v", err)
	}

	if _, err := os.Stat(filepath.Join(cfg.Root, updated.Path())); err != nil {
		t.Errorf("book not at its new path: %v", err)
	}

	got, err := lib.Get(b.ID())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if got.Title() != long || got.Path() != updated.Path() {
		t.Errorf("index holds title %q at %q, want the edited title at %q", got.Title(), got.Path(), updated.Path())
	}
}

func TestMissingBookIsErrBookNotFound(t *testing.T) {
	lib := openTestLibrary(t)

	const id = 999

	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"Get", func() error { _, err := lib.Get(id); return err }},
		{"Edit", func() error { _, err := lib.Edit(id, library.Edits{Status: new("read")}); return err }},
		{"Delete", func() error { return lib.Delete(id) }},
		{"Content", func() error { _, err := lib.Content(id); return err }},
		{"ReadSidecar", func() error { _, err := lib.ReadSidecar(id, "notes.txt"); return err }},
		{"WithSidecars", func() error { return lib.WithSidecars(id, func(*os.Root) error { return nil }) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); !errors.Is(err, library.ErrBookNotFound) {
				t.Errorf("err = %v, want ErrBookNotFound", err)
			}
		})
	}
}

// A typed-nil *reader inside the interface made `r != nil` true, so a caller's
// deferred Close panicked.
func TestContentOfMissingFileReturnsNilReader(t *testing.T) {
	cfg := testConfig(t)
	lib := openLib(t, cfg)
	b := ingestTestEpub(t, lib, buildTestEpub(t, "Vanished"))

	if err := os.Remove(filepath.Join(cfg.Root, b.Path())); err != nil {
		t.Fatal(err)
	}

	r, err := lib.Content(b.ID())
	if err == nil {
		t.Fatal("Content succeeded on a missing file")
	}

	if r != nil {
		t.Errorf("Content returned a non-nil Reader %#v with error %v", r, err)
	}
}

func TestContentServesTheBook(t *testing.T) {
	lib := openTestLibrary(t)
	b := ingestTestEpub(t, lib, buildTestEpub(t, "Open Read"))

	r, err := lib.Content(b.ID())
	if err != nil {
		t.Fatalf("Content: %v", err)
	}
	defer r.Close()

	data, err := io.ReadAll(io.NewSectionReader(r, 0, 1<<20))
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}

	if !bytes.HasPrefix(data, []byte("PK")) {
		t.Errorf("content starts %q, want a zip", data[:min(len(data), 4)])
	}

	cover, err := r.Cover()
	if err != nil {
		t.Fatalf("Cover: %v", err)
	}

	if string(cover) != "placeholder-cover-bytes" {
		t.Errorf("cover = %q, want %q", cover, "placeholder-cover-bytes")
	}

	opf, err := r.(interface{ OPF() ([]byte, error) }).OPF()
	if err != nil {
		t.Fatalf("OPF: %v", err)
	}

	if !strings.Contains(string(opf), "Open Read") {
		t.Errorf("OPF does not contain the title: %s", opf)
	}
}

// fn sees a change committed after the caller's snapshot, so a list rebuilt
// from the book keeps it.
func TestUpdateBuildsOnTheCurrentState(t *testing.T) {
	lib := openTestLibrary(t)
	stale := ingestTestEpub(t, lib, buildTestEpub(t, "Title", "Alice"))

	if _, err := lib.Edit(stale.ID(), library.Edits{Tags: &[]string{"concurrent"}}); err != nil {
		t.Fatalf("Edit: %v", err)
	}

	got, changed, err := lib.Update(stale.ID(), func(b *library.Book) *library.Edits {
		tags := append(b.Tags(), "added")
		return &library.Edits{Tags: &tags}
	})
	if err != nil || !changed {
		t.Fatalf("Update = changed %v, err %v, want a change", changed, err)
	}

	tags := got.Tags()
	slices.Sort(tags)

	if want := []string{"added", "concurrent"}; !slices.Equal(tags, want) {
		t.Errorf("tags = %v, want %v", tags, want)
	}
}

type editCounter struct {
	library.HookBase
	edits int
}

func (c *editCounter) OnEdited(*library.Book, *os.Root, func() (library.Reader, error)) {
	c.edits++
}

func TestUpdateNilWritesNothing(t *testing.T) {
	lib := openTestLibrary(t)
	// Read back, since the index keeps DateModified only to the second.
	before, err := lib.Get(ingestTestEpub(t, lib, buildTestEpub(t, "Title", "Alice")).ID())
	if err != nil {
		t.Fatal(err)
	}

	hook := &editCounter{}
	if err := lib.AddHook(hook); err != nil {
		t.Fatal(err)
	}

	got, changed, err := lib.Update(before.ID(), func(*library.Book) *library.Edits { return nil })
	if err != nil || changed {
		t.Fatalf("Update = changed %v, err %v, want no change", changed, err)
	}

	if got.ID() != before.ID() {
		t.Errorf("Update returned book %d, want the current book %d", got.ID(), before.ID())
	}

	after, err := lib.Get(before.ID())
	if err != nil {
		t.Fatal(err)
	}

	if !after.DateModified().Equal(before.DateModified()) {
		t.Errorf("DateModified moved from %v to %v on a nil Update", before.DateModified(), after.DateModified())
	}

	if hook.edits != 0 {
		t.Errorf("OnEdited fired %d times on a nil Update, want 0", hook.edits)
	}
}

// The id sequence lives in the index, which a deleted file or a schema bump
// discards, and a rebuild re-seeds it from the ids still on disk. A deleted
// newest book's id was then handed out again, to a different book that OPDS
// readers already cached under it.
func TestDeletedIDIsNotReusedAfterTheIndexIsLost(t *testing.T) {
	cfg := testConfig(t)

	lib, err := library.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}

	ingestTestEpub(t, lib, buildTestEpub(t, "First", "Alice"))
	newest := ingestTestEpub(t, lib, buildTestEpub(t, "Second", "Alice"))
	if err := lib.Delete(newest.ID()); err != nil {
		t.Fatal(err)
	}

	if err := lib.Close(); err != nil {
		t.Fatal(err)
	}

	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(cfg.IndexPath + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}

	got := ingestTestEpub(t, openLib(t, cfg), buildTestEpub(t, "Third", "Alice"))
	if got.ID() <= newest.ID() {
		t.Errorf("new book got id %d, want above the deleted %d", got.ID(), newest.ID())
	}
}

// A library from before .last-id, or one restored without it, starts with no
// rebuild to correct it. Open records the highest issued id anyway, so a
// later index loss cannot reuse a deleted book's id.
func TestOpenRecordsTheLastIssuedID(t *testing.T) {
	cfg := testConfig(t)

	lib, err := library.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}

	ingestTestEpub(t, lib, buildTestEpub(t, "First", "Alice"))
	newest := ingestTestEpub(t, lib, buildTestEpub(t, "Second", "Alice"))
	if err := lib.Close(); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(cfg.Root, ".last-id")); err != nil {
		t.Fatal(err)
	}

	lib = openLib(t, cfg)
	if err := lib.Delete(newest.ID()); err != nil {
		t.Fatal(err)
	}

	if err := lib.Close(); err != nil {
		t.Fatal(err)
	}

	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(cfg.IndexPath + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}

	got := ingestTestEpub(t, openLib(t, cfg), buildTestEpub(t, "Third", "Alice"))
	if got.ID() <= newest.ID() {
		t.Errorf("new book got id %d, want above the deleted %d", got.ID(), newest.ID())
	}
}

// An unreadable record is replaced from the index rather than left to fail
// every later read.
func TestOpenReplacesAnUnreadableLastID(t *testing.T) {
	cfg := testConfig(t)

	lib, err := library.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}

	b := ingestTestEpub(t, lib, buildTestEpub(t, "First", "Alice"))
	if err := lib.Close(); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(cfg.Root, ".last-id")
	if err := os.WriteFile(path, []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}

	openLib(t, cfg)

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := strings.TrimSpace(string(data)), strconv.FormatInt(b.ID(), 10); got != want {
		t.Errorf(".last-id = %q after Open, want %q", got, want)
	}
}

func TestTimestampPrecisionContract(t *testing.T) {
	lib := openTestLibrary(t)

	b := ingestTestEpub(t, lib, buildTestEpub(t, "Title", "Alice"))
	if got := b.DateAdded().Nanosecond(); got != 0 {
		t.Errorf("Ingest returned DateAdded with nanoseconds %d, want 0", got)
	}

	if loc := b.DateAdded().Location(); loc != time.UTC {
		t.Errorf("Ingest returned DateAdded in %v, want UTC", loc)
	}

	got, err := lib.Get(b.ID())
	if err != nil {
		t.Fatal(err)
	}

	if !got.DateAdded().Equal(b.DateAdded()) {
		t.Errorf("Get DateAdded %v != Ingest DateAdded %v", got.DateAdded(), b.DateAdded())
	}

	if !got.DateModified().Equal(b.DateModified()) {
		t.Errorf("Get DateModified %v != Ingest DateModified %v", got.DateModified(), b.DateModified())
	}

	newStatus := "read"
	updated, changed, err := lib.Update(b.ID(), func(*library.Book) *library.Edits {
		return &library.Edits{Status: &newStatus}
	})

	if err != nil || !changed {
		t.Fatalf("Update: changed=%v err=%v", changed, err)
	}

	if got := updated.DateModified().Nanosecond(); got != 0 {
		t.Errorf("Update returned DateModified with nanoseconds %d, want 0", got)
	}

	afterEdit, err := lib.Get(b.ID())
	if err != nil {
		t.Fatal(err)
	}

	if !afterEdit.DateModified().Equal(updated.DateModified()) {
		t.Errorf("Get after Update DateModified %v != Update returned %v",
			afterEdit.DateModified(), updated.DateModified())
	}

	if !afterEdit.DateAdded().Equal(b.DateAdded()) {
		t.Errorf("DateAdded changed after Update: was %v, now %v", b.DateAdded(), afterEdit.DateAdded())
	}
}
