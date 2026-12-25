package library_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/filltest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/pdftest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

func TestLifecycle(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	root := config(dir).Root

	b := mustIngest(t, l, epubtest.Simple("Dune", "Frank Herbert"))
	if b.ID() != 1 || b.Path() != "Frank Herbert/Dune (1)/Dune - Frank Herbert.epub" || b.Status() != library.StatusUnread {
		t.Fatalf("ingested as %d %q %q", b.ID(), b.Path(), b.Status())
	}

	// Every consumer joins a book's path to the root, so Search returns it
	// relative, as ingest does.
	if found, err := l.Search(library.Query{}); err != nil || len(found) != 1 || found[0].Path() != b.Path() {
		t.Fatalf("search: %v %+v", err, found)
	}

	for _, c := range []struct {
		data []byte
		want error
	}{
		{epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil), library.ErrDuplicate},
		{[]byte("junk"), library.ErrUnknownFormat},
		{epubtest.Bytes("<package", nil), library.ErrInvalidBook},
		{epubtest.Bytes(epubtest.Simple("Nobody"), nil), library.ErrInvalidBook},
		{epubtest.Bytes(epubtest.OPF("3.0", "<dc:creator>A</dc:creator>"), nil), library.ErrInvalidBook},
	} {
		if _, err := ingest(l, c.data); !errors.Is(err, c.want) {
			t.Errorf("bad ingest: %v, want %v", err, c.want)
		}
	}

	if left, _ := os.ReadDir(config(dir).InboxTemp); len(left) != 0 {
		t.Errorf("failed ingests left %d temp files", len(left))
	}

	// A title and author change moves the directory and rewrites the file.
	b, err := l.Edit(b.ID(), library.Edits{
		Title: new("Dune Messiah"), Authors: &[]library.Author{{Name: "F. Herbert", SortName: "Herbert, F."}},
		Series: new("Dune"), SeriesIndex: new("2"), Tags: &[]string{"sf", "classic"}, Status: new(library.StatusRead),
		Rating: new(4.256), Subjects: &[]string{"Fiction"}, Cover: new(epubtest.PNG(2, 3)),
	})
	epubtest.Must(t, err)

	if b.Path() != "F. Herbert/Dune Messiah (1)/Dune Messiah - F. Herbert.epub" || b.Rating() != 4.26 || b.SeriesIndex() != "2" {
		t.Fatalf("after edit %q rating %v", b.Path(), b.Rating())
	}

	if _, err := os.Stat(filepath.Join(root, "Frank Herbert")); !os.IsNotExist(err) {
		t.Error("old author directory left behind")
	}

	e, err := epub.Open(filepath.Join(root, b.Path()))
	if err != nil || e.Title != "Dune Messiah" || e.Series.Name != "Dune" || e.Authors[0].SortName != "Herbert, F." {
		t.Fatalf("file not rewritten: %v %+v", err, e)
	}

	e.Close()

	if meta, _ := os.ReadFile(filepath.Join(root, b.Dir(), "meta.toml")); !strings.Contains(string(meta), `"classic"`) {
		t.Errorf("meta.toml %s", meta)
	}

	// An index-only edit keeps the series.
	if b, _ = l.Edit(b.ID(), library.Edits{SeriesIndex: new("2.1")}); b.SeriesName() != "Dune" || b.SeriesIndex() != "2.1" {
		t.Errorf("index-only edit: %v %v", b.SeriesName(), b.SeriesIndex())
	}

	_, changed, err := l.Update(b.ID(), func(*library.Book) *library.Edits { return nil })
	if changed || err != nil {
		t.Error("nil Update changed the book", err)
	}

	var ve *library.ValidationError

	_, err = l.Edit(b.ID(), library.Edits{
		Title: new(" "), Authors: &[]library.Author{}, Status: new("lost"), Rating: new(6.0),
		Tags: &[]string{"a", "a"}, Subjects: &[]string{"x", "x"}, SeriesIndex: new("one"),
		Contributors: &[]library.Contributor{{Name: "c"}, {Name: "c"}},
	})
	if !errors.As(err, &ve) || len(*ve) != 8 || strings.Count(err.Error(), "; ") != 7 {
		t.Fatalf("validation: %v", err)
	}

	for _, bad := range []library.Edits{
		{Tags: &[]string{".."}},
		{Tags: &[]string{"a\x01"}},
		{Tags: &[]string{""}},
		{Authors: &[]library.Author{{Name: " "}}},
		{Authors: &[]library.Author{{Name: "A"}, {Name: "A "}}},
		{Contributors: &[]library.Contributor{{Name: "c", Role: "edt"}, {Name: "c", Role: "edt"}}},
		{Language: new("")},
		{Language: new("not a language")},
		{Cover: new([]byte{})},
		{Series: new(""), SeriesIndex: new("2")},
		{Rating: new(-1.0)},
	} {
		if _, err := l.Edit(b.ID(), bad); !errors.As(err, &ve) {
			t.Errorf("%+v accepted: %v", bad, err)
		}
	}

	// A tag's message names what is wrong with the value, not the frontend
	// layout the rule protects.
	for tag, want := range map[string]string{
		"...":     `tag 2 is "...", which is only dots and whitespace`,
		"sci\nfi": `tag 2 is "sci\nfi", which contains a control character`,
	} {
		if _, err := l.Edit(b.ID(), library.Edits{Tags: &[]string{"fiction", tag}}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("tag %q: %v, want %q", tag, err, want)
		}
	}

	if _, err := l.Edit(b.ID(), library.Edits{Cover: new([]byte("not an image"))}); err == nil {
		t.Error("bad cover accepted")
	}

	r, err := l.Content(b.ID())
	epubtest.Must(t, err)

	if cover, err := r.Cover(); err != nil || len(cover) == 0 {
		t.Error("cover", err)
	}

	head := make([]byte, 2)
	if _, err := r.ReadAt(head, 0); err != nil || string(head) != "PK" {
		t.Error("ReadAt", err)
	}

	r.Close()

	if _, err := r.Cover(); !errors.Is(err, library.ErrClosed) || !errors.Is(r.Close(), library.ErrClosed) {
		t.Error("Cover or Close after Close", err)
	}

	if _, err := r.ReadAt(head, 0); !errors.Is(err, library.ErrClosed) {
		t.Error("ReadAt after Close", err)
	}

	epubtest.Must(t, l.WriteSidecar(b.ID(), "note", []byte("hi")))

	if got, err := l.ReadSidecar(b.ID(), "note"); string(got) != "hi" || err != nil {
		t.Error("sidecar", string(got), err)
	}

	if err := l.WithSidecars(b.ID(), func(r *os.Root) error { return library.WriteSidecarFile(r, "two", nil) }); err != nil {
		t.Error(err)
	}

	emma := mustIngest(t, l, epubtest.Simple("Emma", "Jane Austen"))
	if _, err := l.Edit(emma.ID(), library.Edits{SeriesIndex: new("1")}); !errors.As(err, &ve) {
		t.Error("index set on a book in no series:", err)
	}

	// A name over 255 bytes is cut at a rune boundary, since FAT and most
	// filesystems cap a path component there.
	long := mustIngest(t, l, epubtest.Simple(strings.Repeat("é", 200), "A"))
	for part := range strings.SplitSeq(long.Path(), "/") {
		if len(part) > 255 || !utf8.ValidString(part) {
			t.Errorf("path component %d bytes, valid UTF-8 %v", len(part), utf8.ValidString(part))
		}
	}

	epubtest.Must(t, l.Delete(long.ID()))

	if st, _ := l.Stats(); st.Books != 2 || st.Authors != 2 || st.Series != 1 || st.Tags != 2 || st.TotalSize == 0 {
		t.Errorf("stats %+v", st)
	}

	// A deleted book waits in the trash until the next open, and a reindex
	// before then must not bring it back.
	if err := l.Delete(b.ID()); err != nil || l.Reindex() != nil {
		t.Fatal(err)
	}

	for _, err := range []error{
		l.Delete(b.ID()), errOf(l.Get(b.ID())), errOf(l.Content(b.ID())), errOf(l.Edit(b.ID(), library.Edits{})),
		errOf(l.ReadSidecar(b.ID(), "x")), l.WithSidecars(b.ID(), func(*os.Root) error { return nil }),
	} {
		if !errors.Is(err, library.ErrBookNotFound) {
			t.Errorf("after delete: %v", err)
		}
	}

	if _, err := os.Stat(filepath.Join(root, "F. Herbert")); !os.IsNotExist(err) {
		t.Error("deleted book's directory left behind")
	}

	// Ids are never reused, even across a reopen with a rebuilt index.
	l.Close()
	os.Remove(config(dir).IndexPath)

	l = open(t, dir)
	if b := mustIngest(t, l, epubtest.Simple("New", "N")); b.ID() != 4 {
		t.Errorf("id %d reused", b.ID())
	}
}

// The SQL in Search and the Go in Query.Matches answer the same question, and
// a frontend relies on them agreeing.
func TestSearchAgreesWithMatches(t *testing.T) {
	l := open(t, t.TempDir())

	for _, s := range []struct {
		opf   string
		edits library.Edits
	}{
		{epubtest.Simple("Alpha", "Ann Author"), library.Edits{Tags: &[]string{"x"}, Status: new("read"), Rating: new(5.0), Series: new("S"), Publisher: new("P"), Subjects: &[]string{"sub"}}},
		{epubtest.Simple("Beta", "Bob", "Ann Author"), library.Edits{Tags: &[]string{"x", "y"}, Language: new("fr"), Authors: &[]library.Author{{Name: "Bob", SortName: "Bobby"}, {Name: "Ann Author"}}}},
		{
			epubtest.OPF("3.0", `<dc:identifier id="uid">e</dc:identifier><dc:title>Émile</dc:title><dc:creator>Cy</dc:creator><dc:date>2001</dc:date>`),
			library.Edits{Series: new("S"), SeriesIndex: new("2")},
		},
	} {
		b := mustIngest(t, l, s.opf)
		epubtest.Must(t, errOf(l.Edit(b.ID(), s.edits)))
	}

	all, _ := l.Search(library.Query{})
	if len(all) != 3 {
		t.Fatalf("%d books", len(all))
	}

	tested := map[string]bool{}

	for _, q := range []library.Query{
		{Authors: library.AuthorFilter{"Ann Author"}},
		{Authors: library.AuthorFilter{"Bobby"}},
		{Tags: library.TagFilter{"x"}, Status: library.StatusFilter{"unread"}},
		{Series: library.SeriesFilter{"S"}},
		{Subjects: library.SubjectFilter{"sub"}},
		{Publisher: library.PublisherFilter{"P"}},
		{Language: library.LanguageFilter{"fr", "de"}},
		{IDs: library.IDFilter{1, 3}},
		{Titles: library.TitleFilter{Terms: []string{"ALP", "et"}}},
		{Titles: library.TitleFilter{Terms: []string{"Beta", "beta"}, Exact: true}},
		{Titles: library.TitleFilter{Terms: []string{"Émile"}, Exact: true}},
	} {
		qv := reflect.ValueOf(q)
		for i := range qv.NumField() {
			if !qv.Field(i).IsZero() {
				tested[qv.Type().Field(i).Name] = true
			}
		}

		got, err := l.Search(q)
		epubtest.Must(t, err)

		var want []int64

		for _, b := range all {
			if q.Matches(b) {
				want = append(want, b.ID())
			}
		}

		// A filter that selects every book may be one both sides ignore.
		if ids := idsOf(got); !reflect.DeepEqual(ids, want) || len(ids) == 0 || len(ids) == len(all) {
			t.Errorf("%+v: Search %v, Matches %v", q, ids, want)
		}
	}

	for _, f := range reflect.VisibleFields(reflect.TypeFor[library.Query]()) {
		if f.Name != "Order" && f.Name != "Limit" && !tested[f.Name] {
			t.Errorf("no case filters on Query.%s", f.Name)
		}
	}

	for order, want := range map[library.Order][]int64{
		library.OrderSortTitle:    {1, 2, 3},
		library.OrderDateAdded:    {3, 2, 1},
		library.OrderDateModified: {3, 2, 1},
		library.OrderRating:       {1, 2, 3},
		library.OrderPubdate:      {3, 1, 2},
	} {
		got, _ := l.Search(library.Query{Order: order, Limit: 3})
		if ids := idsOf(got); !reflect.DeepEqual(ids, want) {
			t.Errorf("order %v: %v, want %v", order, ids, want)
		}
	}

	if got, _ := l.Search(library.Query{Order: library.OrderDateAdded, Limit: 2}); !reflect.DeepEqual(idsOf(got), []int64{3, 2}) {
		t.Errorf("limit 2: %v", idsOf(got))
	}

	if got, _ := l.Search(library.Query{Order: library.OrderDateAdded, Limit: 1}); !reflect.DeepEqual(idsOf(got), []int64{3}) {
		t.Errorf("limit 1: %v", idsOf(got))
	}

	authors, _ := l.Authors()
	series, _ := l.Series()
	tags, _ := l.Tags()

	for _, c := range []struct{ got, want []library.Facet }{
		{authors, []library.Facet{{Name: "Ann Author", Count: 2}, {Name: "Bob", Count: 1}, {Name: "Cy", Count: 1}}},
		{series, []library.Facet{{Name: "S", Count: 2}}},
		{tags, []library.Facet{{Name: "x", Count: 2}, {Name: "y", Count: 1}}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("facets %v, want %v", c.got, c.want)
		}
	}
}

func idsOf(bs []*library.Book) []int64 {
	var out []int64
	for _, b := range bs {
		out = append(out, b.ID())
	}

	return out
}

// The library is copied to FAT media as is, so every directory and file name
// replaces each character FAT forbids.
func TestNamesAreFATSafe(t *testing.T) {
	l := open(t, t.TempDir())
	b := mustIngest(t, l, epubtest.Simple("Plain", "A"))

	edited, err := l.Edit(b.ID(), library.Edits{
		Title:   new(`a\b:c*d?e"f<g>h|i/j. `),
		Authors: &[]library.Author{{Name: "x:y"}},
	})
	epubtest.Must(t, err)

	if got, want := edited.Path(), filepath.Join("x-y", fmt.Sprintf("a-b-c-d-e-f-g-h-i-j (%d)", b.ID()), "a-b-c-d-e-f-g-h-i-j - x-y.epub"); got != want {
		t.Errorf("path %q, want %q", got, want)
	}
	// Only the names change. The values keep every character.
	if edited.Title() != `a\b:c*d?e"f<g>h|i/j.` || edited.Authors()[0].Name != "x:y" {
		t.Errorf("title %q, authors %+v", edited.Title(), edited.Authors())
	}
}

// A book filed before names were made FAT-safe keeps a ':' in its file name,
// in the directory the layout still gives it. The next edit renames the file
// in place. It once failed with "destination already exists".
func TestEditRenamesALegacyFileName(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	b := mustIngest(t, l, epubtest.Simple("Title: Sub", "A"))

	root := config(dir).Root
	legacy := filepath.Join(root, b.Dir(), "Title: Sub - A.epub")
	epubtest.Must(t, os.Rename(filepath.Join(root, b.Path()), legacy))
	epubtest.Must(t, l.Reindex())

	edited, err := l.Edit(b.ID(), library.Edits{Status: new("reading")})
	epubtest.Must(t, err)

	if edited.Filename() != "Title- Sub - A.epub" || edited.Status() != "reading" {
		t.Errorf("file %q, status %q", edited.Filename(), edited.Status())
	}

	if _, err := os.Stat(filepath.Join(root, edited.Path())); err != nil {
		t.Error(err)
	}

	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("legacy name left behind: %v", err)
	}
}

// An edit that lengthens a title past 255 bytes cuts the directory and file
// names to fit, keeping the " (id)" suffix that IDFromPath reads back and the
// file extension. A name that fits is never cut.
func TestNamesFitTheCap(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	b := mustIngest(t, l, epubtest.Simple("Short", "A"))
	dirSuffix, fileSuffix := fmt.Sprintf(" (%d)", b.ID()), " - A.epub"

	// Each length puts one name exactly at the cap or one byte past it.
	for _, n := range []int{255 - len(fileSuffix), 256 - len(fileSuffix), 255 - len(dirSuffix), 256 - len(dirSuffix), 400} {
		title := strings.Repeat("t", n)

		edited, err := l.Edit(b.ID(), library.Edits{Title: &title})
		epubtest.Must(t, err)

		// The cut drops trailing spaces and dots, so a cut name may be short.
		for _, name := range []struct{ got, uncut, kept string }{
			{filepath.Base(edited.Dir()), title + dirSuffix, dirSuffix},
			{edited.Filename(), title + fileSuffix, ".epub"},
		} {
			if len(name.uncut) <= 255 && name.got != name.uncut || len(name.got) > 255 || !strings.HasSuffix(name.got, name.kept) {
				t.Errorf("title of %d bytes: %q (%d bytes)", n, name.got, len(name.got))
			}
		}

		if _, err := os.Stat(filepath.Join(config(dir).Root, edited.Path())); err != nil {
			t.Error(err)
		}

		// A move that failed after the rewrite once left the index on the old
		// title and path.
		got, err := l.Get(b.ID())
		epubtest.Must(t, err)

		if got.Title() != title || got.Path() != edited.Path() {
			t.Errorf("title of %d bytes: index holds %q at %q, want %q", n, got.Title(), got.Path(), edited.Path())
		}
	}

	l.Close()
	l = open(t, dir)
	epubtest.Must(t, l.Reindex())

	if got, err := l.Get(b.ID()); err != nil || len(got.Title()) != 400 {
		t.Errorf("after reindex: %v", err)
	}
}

// Every Edits field reaches the returned Book, the index and the files, so a
// field missing from any step of docs/adding-a-field.md fails here. Each field
// is read back through the Book method of the same name.
func TestEveryEditPersists(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	b := mustIngest(t, l, epubtest.Simple("Before", "A"))

	var e library.Edits
	filltest.Fill(&e, map[string]any{
		"Authors.ID":  int64(0),
		"Language":    new("fr"),
		"SeriesIndex": new("3"),
		"Status":      new(library.StatusRead),
		"Rating":      new(4.5),
		"Cover":       new(epubtest.PNG(3, 2)),
		"Fields":      (*map[string][]string)(nil), // an epub has none of its own
	})

	getters := map[string]func(*library.Book) any{
		"Series": func(b *library.Book) any { return b.SeriesName() },
		"Cover": func(b *library.Book) any {
			r, err := l.Content(b.ID())
			epubtest.Must(t, err)

			defer r.Close()

			cover, _ := r.Cover()

			return cover
		},
	}

	check := func(stage string, b *library.Book) {
		ev := reflect.ValueOf(e)
		for i := range ev.NumField() {
			name := ev.Type().Field(i).Name
			if ev.Field(i).IsNil() {
				continue
			}

			get, ok := getters[name]
			if !ok {
				m := reflect.ValueOf(b).MethodByName(name)
				if !m.IsValid() {
					t.Fatalf("Book has no %s method; add a getter for Edits.%s here", name, name)
				}

				get = func(*library.Book) any { return m.Call(nil)[0].Interface() }
			}

			if got, want := get(b), ev.Field(i).Elem().Interface(); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s = %v, want %v", stage, name, got, want)
			}
		}
	}

	edited, err := l.Edit(b.ID(), e)
	epubtest.Must(t, err)
	check("edited", edited)

	get := func() *library.Book {
		b, err := l.Get(b.ID())
		epubtest.Must(t, err)

		return b
	}

	l.Close()

	l = open(t, dir)

	check("reopened", get())

	epubtest.Must(t, l.Reindex())
	check("reindexed", get())
}

// CoverSize and Size are stored as integers and read back through the same
// index path as the other book fields, including after a cover edit and a
// rebuild from the files.
func TestIntegerFieldsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)

	coveredBytes := epubtest.Bytes(epubtest.Simple("With Cover", "A"), nil)
	covered, err := ingest(l, coveredBytes)
	epubtest.Must(t, err)

	bareOPF := `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="uid">urn:uuid:bare</dc:identifier>
<dc:title>Bare</dc:title>
<dc:creator>B</dc:creator>
<dc:language>en</dc:language>
</metadata>
<manifest>
<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
</manifest>
<spine toc="ncx"/>
</package>`
	bareBytes := epubtest.Bytes(bareOPF, map[string]string{
		"OEBPS/cover.png":   "",
		"OEBPS/cover.xhtml": "",
	})
	bare, err := ingest(l, bareBytes)
	epubtest.Must(t, err)

	check := func(stage string, coveredSize, coveredFileSize int64) {
		t.Helper()

		got, err := l.Get(covered.ID())
		epubtest.Must(t, err)

		if got.CoverSize() != coveredSize || got.Size() != coveredFileSize {
			t.Errorf("%s: covered book cover size %d, file size %d; want %d, %d",
				stage, got.CoverSize(), got.Size(), coveredSize, coveredFileSize)
		}

		gotBare, err := l.Get(bare.ID())
		epubtest.Must(t, err)

		if gotBare.CoverPath() != "" || gotBare.CoverSize() != 0 || gotBare.Size() != int64(len(bareBytes)) {
			t.Errorf("%s: bare book cover path %q, cover size %d, file size %d",
				stage, gotBare.CoverPath(), gotBare.CoverSize(), gotBare.Size())
		}
	}

	coverSize := int64(len(epubtest.PNG(4, 4)))
	fileSize := int64(len(coveredBytes))
	check("ingested", coverSize, fileSize)

	newCover := epubtest.PNG(3, 2)
	edited, err := l.Edit(covered.ID(), library.Edits{Cover: new(newCover)})
	epubtest.Must(t, err)

	coverSize = int64(len(newCover))
	fileSize = edited.Size()
	check("after edit", coverSize, fileSize)

	l.Close()
	l = open(t, dir)

	check("reopened", coverSize, fileSize)

	epubtest.Must(t, l.Reindex())
	check("reindexed", coverSize, fileSize)
}

// The filesystem is the source of truth (adrs/0002-filesystem-as-source-of-truth.md),
// and the index catches up when it drifts (adrs/0022-reindex-only-on-drift.md).
func TestReopenFollowsDisk(t *testing.T) {
	dir := t.TempDir()
	root := config(dir).Root

	l := open(t, dir)
	a := mustIngest(t, l, epubtest.Simple("Kept", "A"))
	b := mustIngest(t, l, epubtest.Simple("Changed", "B"))

	// A second process is locked out.
	if _, err := library.Open(config(dir)); !errors.Is(err, library.ErrLibraryLocked) {
		t.Fatalf("second Open: %v", err)
	}

	l.Close()

	// Retitle one book behind the library's back, and leave an unreadable book,
	// a directory whose book file is gone, a directory the server cannot read,
	// and a stale save temp file beside the others.
	e, _ := epub.Open(filepath.Join(root, b.Path()))
	e.Title = "Retitled"

	epubtest.Must(t, e.Save())

	e.Close()

	for _, d := range []string{"X/Broken (9)", "Y/Orphan (11)", "Z/Locked (12)"} {
		epubtest.Must(t, os.MkdirAll(filepath.Join(root, d), 0o755))
	}

	epubtest.Write(t, filepath.Join(root, "X", "Broken (9)", "Broken - X.epub"), []byte("junk"))
	epubtest.Write(t, filepath.Join(root, "X", "Broken (9)", "meta.toml"), []byte("id = ["))
	epubtest.Write(t, filepath.Join(root, a.Dir(), ".epub-save-1.tmp"), nil)
	epubtest.Write(t, filepath.Join(root, "Y", "Orphan (11)", "meta.toml"), []byte("id = 11\n"))

	epubtest.Must(t, os.Chmod(filepath.Join(root, "Z", "Locked (12)"), 0))

	l = open(t, dir)

	got, err := l.Get(b.ID())
	if err != nil || got.Title() != "Retitled" || got.Path() != "B/Retitled (2)/Retitled - B.epub" {
		t.Fatalf("drift not picked up: %v %v", err, got)
	}

	if _, err := os.Stat(filepath.Join(root, a.Dir(), ".epub-save-1.tmp")); !os.IsNotExist(err) {
		t.Error("stale temp file survived Open")
	}

	// The unreadable book's id is reserved from its directory name, so the next
	// ingest skips it.
	if n := mustIngest(t, l, epubtest.Simple("Next", "N")); n.ID() != 10 {
		t.Errorf("next id %d", n.ID())
	}

	// The index cannot see the skipped book, so ingest checks the tree too.
	if _, err := ingest(l, epubtest.Bytes(epubtest.Simple("Broken", "X"), nil)); !errors.Is(err, library.ErrDuplicateOnDisk) {
		t.Errorf("ingest over a skipped book: %v", err)
	}

	epubtest.Must(t, l.Reindex())

	if all, _ := l.Search(library.Query{}); len(all) != 3 {
		t.Errorf("%d books after Reindex", len(all))
	}

	l.Close()

	// With nothing changed on disk, a reopen trusts the index.
	var logs bytes.Buffer

	defer slog.SetDefault(slog.Default())

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))

	open(t, dir).Close()

	if !strings.Contains(logs.String(), "index is clean") {
		t.Errorf("clean reopen reindexed:\n%s", logs.String())
	}

	// A copied book directory duplicates an id, which fails the open
	// (adrs/0013-duplicate-ids-hard-error.md).
	copyDir(t, filepath.Join(root, a.Dir()), filepath.Join(root, "Copy", "Kept (1)"))

	if _, err := library.Open(config(dir), library.WithForceReindex()); err == nil {
		t.Fatal("duplicate id opened")
	}
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()

	epubtest.Must(t, os.CopyFS(to, os.DirFS(from)))
}

type panicky struct{ library.HookBase }

func (panicky) Setup(string, string) error { panic("setup") }

type recorder struct {
	library.HookBase
	events   []string
	optional []library.Field
	setup    error
}

func (r *recorder) Setup(string, string) error { return r.setup }

// PreParse hands back a copy, as a converting hook would.
func (r *recorder) PreParse(src, tempDir string) (string, error) {
	dst := filepath.Join(tempDir, "converted.epub")

	data, err := os.ReadFile(src)
	if err == nil {
		err = os.WriteFile(dst, data, 0o644)
	}

	return dst, err
}

func (r *recorder) PreCommit(bib *library.Bib, optional []library.Field) error {
	r.optional = optional

	bib.Subjects = append(bib.Subjects, "hooked")
	bib.Authors = append(bib.Authors, library.Author{Name: "Hook"})
	bib.Series = &library.Series{Name: "Hooked", Index: "3"}
	bib.Contributors = []library.Contributor{{Name: "Ed", Role: "edt"}}

	return nil
}

func (r *recorder) OnIngested(b *library.Book, _ *os.Root, open func() (library.Reader, error)) {
	rd, err := open()
	if err == nil {
		rd.Close()
	}

	r.events = append(r.events, "ingested "+b.Title())
}

func (r *recorder) OnEdited(b *library.Book, _ *os.Root, _ func() (library.Reader, error)) {
	r.events = append(r.events, "edited "+b.Title())
}

func (r *recorder) OnDeleting(b *library.Book, _ *os.Root, _ func() (library.Reader, error)) {
	r.events = append(r.events, "deleting "+b.Title())
}

func (r *recorder) OnDeleted(int64) { panic("a panicking hook must not stop the others") }

func TestHooks(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)

	if l.AddHook(&recorder{setup: errors.New("no")}) == nil || l.AddHook(panicky{}) == nil {
		t.Fatal("failed Setup registered")
	}

	r := &recorder{}
	epubtest.Must(t, l.AddHook(r))

	b := mustIngest(t, l, epubtest.Simple("Amend", "A"))
	if !slices.Contains(b.Subjects(), "hooked") || len(b.Authors()) != 2 || b.SeriesName() != "Hooked" || len(b.Contributors()) != 1 {
		t.Errorf("PreCommit amendment lost: %v %v %v %v", b.Subjects(), b.Authors(), b.Series(), b.Contributors())
	}

	if e, _ := epub.Open(filepath.Join(config(dir).Root, b.Path())); !slices.Contains(e.Subjects, "hooked") {
		t.Error("PreCommit amendment not written to the file")
	}

	want, err := l.OptionalFields(b.Format())
	if err != nil || !slices.Contains(want, library.FieldSortTitle) || !slices.Equal(r.optional, want) {
		t.Errorf("PreCommit got fields %v; the library reports %v, %v", r.optional, want, err)
	}

	if _, err := l.OptionalFields("mobi"); !errors.Is(err, library.ErrUnknownFormat) {
		t.Errorf("OptionalFields of an unknown format: %v", err)
	}

	epubtest.Must(t, errOf(l.Edit(b.ID(), library.Edits{Title: new("Renamed")})))

	epubtest.Must(t, l.Delete(b.ID()))

	if want := []string{"ingested Amend", "edited Renamed", "deleting Renamed"}; !reflect.DeepEqual(r.events, want) {
		t.Errorf("events %v", r.events)
	}
}

// Ingest moves a book from InboxTemp to Root by rename, so Open refuses two
// filesystems.
func TestOpenRefusesInboxOnAnotherFilesystem(t *testing.T) {
	shm, err := os.MkdirTemp("/dev/shm", "ebookfs") //nolint:usetesting // t.TempDir cannot pick a filesystem
	if err != nil {
		t.Skip("no /dev/shm:", err)
	}
	defer os.RemoveAll(shm)

	cfg := config(t.TempDir())
	cfg.InboxTemp = shm

	if l, err := library.Open(cfg); err == nil {
		l.Close()
		t.Fatal("opened with the inbox on another filesystem")
	}
}

// A failed edit loses nothing. A failed rewrite leaves the book as it was. A
// failed directory move comes after the rewrite, so the file holds the edit,
// and the pending row it leaves makes the next open reindex from the file
// (adrs/0002-filesystem-as-source-of-truth.md). Only the epub holds
// bibliographic fields (adrs/0012-epub-internal-metadata-is-source-of-truth.md).
func TestFailedEditLosesNothing(t *testing.T) {
	dir := t.TempDir()
	root := config(dir).Root
	l := open(t, dir)
	b := mustIngest(t, l, epubtest.Simple("Kept", "A"))

	if meta, _ := os.ReadFile(filepath.Join(root, b.Dir(), "meta.toml")); strings.Contains(string(meta), "Kept") {
		t.Errorf("meta.toml holds a bibliographic field:\n%s", meta)
	}

	if !epubtest.EnforcesPermissions(t) {
		t.SkipNow()
	}

	for _, c := range []struct{ readOnly, want string }{{filepath.Join(root, b.Dir()), "Kept"}, {root, "Lost"}} {
		epubtest.Must(t, os.Chmod(c.readOnly, 0o555))

		_, err := l.Edit(b.ID(), library.Edits{Title: new("Lost"), Authors: &[]library.Author{{Name: "B"}}})

		epubtest.Must(t, os.Chmod(c.readOnly, 0o755))

		files, _ := filepath.Glob(filepath.Join(root, "*", "*", "*.epub"))
		e, openErr := epub.Open(files[0])

		if err == nil || openErr != nil || len(files) != 1 || e.Title != c.want {
			t.Fatalf("%s read-only: edit %v, files %v, open %v", c.readOnly, err, files, openErr)
		}

		e.Close()
	}

	l.Close()
	l = open(t, dir)

	got, _ := l.Get(b.ID())
	if e, err := epub.Open(filepath.Join(root, got.Path())); err != nil || got.Title() != "Lost" || e.Title != "Lost" {
		t.Fatalf("after reopen: index %q, file %v %v", got.Title(), e, err)
	}
}

// Open creates every path it is given, and fails if it cannot.
func TestOpenFailsWithoutItsPaths(t *testing.T) {
	if !epubtest.EnforcesPermissions(t) {
		t.SkipNow()
	}

	ro := t.TempDir()
	epubtest.Must(t, os.Chmod(ro, 0o555))

	for _, set := range []func(*library.Config){
		func(c *library.Config) { c.Root = filepath.Join(ro, "lib") },
		func(c *library.Config) { c.InboxTemp = filepath.Join(ro, "tmp") },
		func(c *library.Config) { c.IndexPath = filepath.Join(ro, "x", "index.db") },
		func(c *library.Config) { c.StateDir = filepath.Join(ro, "state") },
	} {
		cfg := config(t.TempDir())
		set(&cfg)

		if l, err := library.Open(cfg); err == nil {
			l.Close()
			t.Errorf("opened with %+v", cfg)
		}
	}
}

type stubHook struct {
	library.HookBase
	preParse, preCommit error
	amend               func(*library.Bib)
}

func (h stubHook) PreParse(string, string) (string, error) { return "", h.preParse }

func (h stubHook) PreCommit(bib *library.Bib, _ []library.Field) error {
	if h.amend != nil {
		h.amend(bib)
	}

	return h.preCommit
}

// PreCommit's amendments are held to the rules of an edit.
func TestHooksAbortIngest(t *testing.T) {
	for name, tc := range map[string]struct {
		hook stubHook
		want string
	}{
		"PreParse error":      {stubHook{preParse: errors.New("refused")}, "refused"},
		"PreCommit error":     {stubHook{preCommit: errors.New("refused")}, "refused"},
		"blank title":         {stubHook{amend: func(b *library.Bib) { b.Title = "  " }}, "title: "},
		"repeated author":     {stubHook{amend: func(b *library.Bib) { b.Authors = append(b.Authors, b.Authors[0]) }}, "authors: "},
		"undeclared field":    {stubHook{amend: func(b *library.Bib) { b.Fields = map[string][]string{"volume": {"2"}} }}, "volume: "},
		"bad series position": {stubHook{amend: func(b *library.Bib) { b.Series = &library.Series{Name: "S", Index: "one"} }}, "series_index: "},
		"read-only field":     {stubHook{amend: func(b *library.Bib) { b.Pubdate = "1999" }}, "pubdate is read-only"},
	} {
		t.Run(name, func(t *testing.T) {
			l := open(t, t.TempDir())
			epubtest.Must(t, l.AddHook(tc.hook))

			if _, err := ingest(l, epubtest.Bytes(epubtest.Simple("T", "A"), nil)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Ingest error = %v, want %q", err, tc.want)
			}

			if books, err := l.Search(library.Query{}); err != nil || len(books) != 0 {
				t.Errorf("Search = %d books (err %v), want none", len(books), err)
			}
		})
	}
}

type stagedHook struct {
	library.HookBase
	staged string
}

func (h *stagedHook) PreParse(src, _ string) (string, error) {
	h.staged = src
	return "", nil
}

func TestPreParseSeesTheStagedEpub(t *testing.T) {
	l := open(t, t.TempDir())
	h := &stagedHook{}
	epubtest.Must(t, l.AddHook(h))

	mustIngest(t, l, epubtest.Simple("T", "A"))

	if filepath.Ext(h.staged) != ".epub" {
		t.Errorf("PreParse got %q, want a path with the format's extension", h.staged)
	}

	if _, err := os.Stat(h.staged); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("staged file left after ingest: %v", err)
	}
}

func TestCreateIngestFailsOnAnUnwritableInbox(t *testing.T) {
	if !epubtest.EnforcesPermissions(t) {
		return
	}

	dir := t.TempDir()
	l := open(t, dir)

	epubtest.Must(t, os.Chmod(config(dir).InboxTemp, 0o555))
	t.Cleanup(func() { _ = os.Chmod(config(dir).InboxTemp, 0o755) })

	if _, err := l.CreateIngest(""); err == nil {
		t.Error("CreateIngest succeeded in a read-only inbox")
	}
}

func TestDiscardedUploadLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)

	h, err := l.CreateIngest("dune.epub")
	epubtest.Must(t, err)

	_, err = h.WriteAt(epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil), 0)
	epubtest.Must(t, err)

	h.Discard()

	if staged, _ := os.ReadDir(filepath.Join(dir, "tmp")); len(staged) != 0 {
		t.Errorf("staged files after a discard: %v", staged)
	}

	if _, err := h.Ingest(); err == nil {
		t.Error("ingested a discarded upload")
	}

	// A deferred Discard runs after Ingest too.
	h, err = l.CreateIngest("dune.epub")
	epubtest.Must(t, err)

	_, err = h.WriteAt(epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil), 0)
	epubtest.Must(t, err)

	b, err := h.Ingest()
	epubtest.Must(t, err)
	h.Discard()

	r, err := l.Content(b.ID())
	epubtest.Must(t, err)
	r.Close()
}

// A directory where meta.toml goes fails the ingest after the book file is in
// place. The cleanup has to clear the pending write too, or the next open
// rebuilds the index.
func TestFailedIngestLeavesACleanIndex(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	bookDir := filepath.Join(config(dir).Root, "A", "T (1)")
	epubtest.Must(t, os.MkdirAll(filepath.Join(bookDir, "meta.toml"), 0o755))

	if _, err := ingest(l, epubtest.Bytes(epubtest.Simple("T", "A"), nil)); err == nil {
		t.Fatal("Ingest succeeded with meta.toml's name taken")
	}

	if _, err := os.Stat(bookDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("book directory left behind: %v", err)
	}

	epubtest.Must(t, l.Close())

	var logs bytes.Buffer

	defer slog.SetDefault(slog.Default())

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	open(t, dir)

	if !strings.Contains(logs.String(), "index is clean") {
		t.Errorf("reopening after a failed ingest rebuilt the index:\n%s", logs.String())
	}
}

type editHook struct {
	library.HookBase
	edited int
}

func (h *editHook) OnEdited(*library.Book, *os.Root, func() (library.Reader, error)) { h.edited++ }

// A file where the book's sidecar directory goes keeps the hook from being
// handed one, so the edit lands and the hook is skipped.
func TestEditSkipsHooksWhenSidecarsCannotOpen(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	h := &editHook{}
	epubtest.Must(t, l.AddHook(h))

	b := mustIngest(t, l, epubtest.Simple("T", "A"))
	sidecar := filepath.Join(config(dir).Root, filepath.Dir(b.Path()), ".sidecar")
	epubtest.Must(t, os.RemoveAll(sidecar))
	epubtest.Must(t, os.WriteFile(sidecar, nil, 0o644))

	rating := 3.0
	if _, err := l.Edit(b.ID(), library.Edits{Rating: &rating}); err != nil {
		t.Fatal(err)
	}

	if h.edited != 0 {
		t.Errorf("OnEdited ran %d times without sidecars", h.edited)
	}
}

// A typed-nil Reader inside the interface would make r != nil true, so a
// caller's deferred Close would panic.
func TestContentOfAMissingFileReturnsNilReader(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	b := mustIngest(t, l, epubtest.Simple("T", "A"))
	epubtest.Must(t, os.Remove(filepath.Join(config(dir).Root, b.Path())))

	r, err := l.Content(b.ID())
	if err == nil || r != nil {
		t.Errorf("Content = %#v, %v; want a nil Reader and an error", r, err)
	}
}

func TestCoverOfABookWithoutOne(t *testing.T) {
	l := open(t, t.TempDir())
	b, err := ingest(l, epubtest.Bytes(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">x</dc:identifier>
<dc:title>T</dc:title><dc:creator>A</dc:creator></metadata>
<manifest><item id="ch1" href="chapter1.xhtml" media-type="application/xhtml+xml"/></manifest>
<spine><itemref idref="ch1"/></spine>
</package>`, map[string]string{
		"OEBPS/chapter1.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body/></html>`,
		"OEBPS/cover.png":      "",
		"OEBPS/cover.xhtml":    "",
		"OEBPS/toc.ncx":        "",
	}))
	epubtest.Must(t, err)

	r, err := l.Content(b.ID())
	epubtest.Must(t, err)

	defer r.Close()

	if _, err := r.Cover(); !errors.Is(err, library.ErrNoCover) {
		t.Errorf("Cover err = %v, want ErrNoCover", err)
	}
}

// A title edit that asks for the title the book already has changes nothing,
// so the sort title the file gives stays.
func TestSameTitleEditKeepsTheSortTitle(t *testing.T) {
	l := open(t, t.TempDir())
	b := mustIngest(t, l, epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier>
<dc:title id="t">The Title</dc:title><meta refines="#t" property="file-as">Title, The</meta>
<dc:creator>A</dc:creator>`))

	b, err := l.Edit(b.ID(), library.Edits{Title: new("The Title")})
	epubtest.Must(t, err)

	if b.SortTitle() != "Title, The" {
		t.Errorf("sort title = %q, want Title, The", b.SortTitle())
	}
}

// A book is a duplicate when its title and its set of authors match one
// already filed. Order is ignored, and a subset or superset of the authors is
// another book.
func TestIngestDuplicateRule(t *testing.T) {
	for name, tc := range map[string]struct {
		first, second []string
		want          error
	}{
		"author order is ignored":        {[]string{"Neil Gaiman", "Terry Pratchett"}, []string{"Terry Pratchett", "Neil Gaiman"}, library.ErrDuplicate},
		"another author is another book": {[]string{"Alice"}, []string{"Bob"}, nil},
		"fewer authors is another book":  {[]string{"Neil Gaiman", "Terry Pratchett"}, []string{"Neil Gaiman"}, nil},
		"more authors is another book":   {[]string{"Alice"}, []string{"Alice", "Bob"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			l := open(t, t.TempDir())
			mustIngest(t, l, epubtest.Simple("Good Omens", tc.first...))

			if _, err := ingest(l, epubtest.Bytes(epubtest.Simple("Good Omens", tc.second...), nil)); !errors.Is(err, tc.want) {
				t.Errorf("second ingest: %v, want %v", err, tc.want)
			}
		})
	}
}

// The identity a duplicate is found by follows an edit, survives one of the
// sidecar alone, and is rebuilt by a reindex.
func TestDuplicateRuleAfterEditAndReindex(t *testing.T) {
	l := open(t, t.TempDir())
	id := mustIngest(t, l, epubtest.Simple("Old", "A")).ID()

	for _, e := range []library.Edits{{Title: new("New")}, {Tags: &[]string{"x"}}} {
		_, err := l.Edit(id, e)
		epubtest.Must(t, err)
	}

	check := func(stage string) {
		if _, err := ingest(l, epubtest.Bytes(epubtest.Simple("New", "A"), nil)); !errors.Is(err, library.ErrDuplicate) {
			t.Errorf("%s: second New: %v", stage, err)
		}
	}

	check("edited")
	epubtest.Must(t, l.Reindex())
	check("reindexed")
	mustIngest(t, l, epubtest.Simple("Old", "A"))
}

// Unescaped, "%" and "_" are LIKE wildcards and "\" is the ESCAPE character,
// so each would match more books than its title holds.
func TestTitleSearchIsLiteral(t *testing.T) {
	l := open(t, t.TempDir())
	ids := map[string]int64{}

	for _, title := range []string{"100% Pure", "100 Pure", "a_b", "axb", `C:\x`, "C:x"} {
		ids[title] = mustIngest(t, l, epubtest.Simple(title, "A")).ID()
	}

	for term, want := range map[string]string{"0%": "100% Pure", "a_b": "a_b", `:\x`: `C:\x`} {
		got, err := l.Search(library.Query{Titles: library.TitleFilter{Terms: []string{term}}})
		epubtest.Must(t, err)

		if len(got) != 1 || got[0].ID() != ids[want] {
			t.Errorf("%q matched %d books, want only %q", term, len(got), want)
		}
	}
}

// Frontends read a Book from many goroutines without a lock, so neither an
// edit nor a caller writing through a getter may change one handed out.
func TestBooksHandedOutNeverChange(t *testing.T) {
	l := open(t, t.TempDir())
	b := mustIngest(t, l, epubtest.Simple("Before", "Alice"))

	held, err := l.Edit(b.ID(), library.Edits{Tags: &[]string{"kept"}, Series: new("Saga"), SeriesIndex: new("1")})
	epubtest.Must(t, err)

	epubtest.Must(t, errOf(l.Edit(b.ID(), library.Edits{Title: new("After"), Tags: &[]string{"new"}})))

	held.Authors()[0].Name = "Mallory"
	held.Tags()[0] = "injected"
	held.Series().Name = "Injected"

	if held.Title() != "Before" || held.Authors()[0].Name != "Alice" || held.Tags()[0] != "kept" || held.Series().Name != "Saga" {
		t.Errorf("held book changed: %q %+v %v %+v", held.Title(), held.Authors(), held.Tags(), held.Series())
	}
}

// ADR-0037, wherever the library reads a file. An edit leaves the repeats of
// the fields it does not name.
func TestRepeatedValuesCountOnce(t *testing.T) {
	l := open(t, t.TempDir())
	opf := epubtest.OPF("2.0", `<dc:title>T</dc:title>
<dc:creator>B</dc:creator><dc:creator>A</dc:creator><dc:creator>B</dc:creator>
<dc:subject>y</dc:subject><dc:subject>x</dc:subject><dc:subject>y</dc:subject>
<dc:contributor opf:role="edt">C</dc:contributor><dc:contributor opf:role="ill">C</dc:contributor><dc:contributor opf:role="edt">C</dc:contributor>`)
	ingested := mustIngest(t, l, opf)

	edited, err := l.Edit(ingested.ID(), library.Edits{Title: new("New")})
	epubtest.Must(t, err)

	epubtest.Must(t, l.Reindex())

	reindexed, err := l.Get(ingested.ID())
	epubtest.Must(t, err)

	epubtest.Must(t, l.AddHook(stubHook{amend: func(b *library.Bib) { b.Publisher = "P" }}))
	amended := mustIngest(t, l, opf)

	want := []any{
		[]library.Author{{Name: "B"}, {Name: "A"}},
		[]string{"y", "x"},
		[]library.Contributor{{Name: "C", Role: "edt"}, {Name: "C", Role: "ill"}},
	}
	for stage, b := range map[string]*library.Book{"ingested": ingested, "edited": edited, "reindexed": reindexed, "amended": amended} {
		if got := []any{b.Authors(), b.Subjects(), b.Contributors()}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", stage, got, want)
		}
	}
}

// The epub is replaced with junk, so an edit that opens it fails.
func TestEditOfSidecarFieldsLeavesTheFileClosed(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	b := mustIngest(t, l, epubtest.Simple("T", "A"))
	epubtest.Write(t, filepath.Join(config(dir).Root, b.Path()), []byte("junk"))

	epubtest.Must(t, errOf(l.Edit(b.ID(), library.Edits{Tags: &[]string{"x"}})))
}

func TestUntitledPDFIsNamedAfterItsUpload(t *testing.T) {
	untitled := pdftest.Bytes(t, pdf.Metadata{Publisher: "P"})
	// Equal in length, to keep the offsets in the cross-reference table right.
	signed := bytes.Replace(untitled, []byte("/Type/Catalog/Pages 2 0 R"), []byte("/AcroForm<</SigFlags 3>> "), 1)

	for name, tc := range map[string]struct {
		upload string
		data   []byte
		want   string
		err    error
	}{
		"extension dropped":     {"Go Manual.PDF", untitled, "Go Manual", nil},
		"dot in the name":       {"Vol. 2", untitled, "Vol. 2", nil},
		"no name":               {"", untitled, "", library.ErrInvalidBook},
		"only an extension":     {".pdf", untitled, "", library.ErrInvalidBook},
		"a title of its own":    {"x.pdf", pdftest.Bytes(t, pdf.Metadata{Title: "Own"}), "Own", nil},
		"signed, so unwritable": {"x.pdf", signed, "", pdf.ErrUneditable},
		"an epub needs its own": {"x.epub", epubtest.Bytes(epubtest.OPF("3.0", `<dc:creator>A</dc:creator>`), nil), "", library.ErrInvalidBook},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			l := open(t, dir)

			h, err := l.CreateIngest(tc.upload)
			epubtest.Must(t, err)

			_, err = h.WriteAt(tc.data, 0)
			epubtest.Must(t, err)

			b, err := h.Ingest()
			if !errors.Is(err, tc.err) {
				t.Fatalf("Ingest = %v, want %v", err, tc.err)
			}

			if err != nil {
				return
			}

			f, err := pdf.Open(filepath.Join(config(dir).Root, b.Path()))
			epubtest.Must(t, err)

			defer f.Close()

			if b.Title() != tc.want || f.Title != tc.want {
				t.Errorf("title = %q, %q in the file, want %q", b.Title(), f.Title, tc.want)
			}
		})
	}
}
