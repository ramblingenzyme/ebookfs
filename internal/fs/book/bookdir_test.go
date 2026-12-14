package book

import (
	"slices"
	"testing"

	"github.com/ramblingenzyme/go9p/fs"
	"github.com/ramblingenzyme/go9p/proto"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/fstest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/libtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/util"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func newTestBookDir(t *testing.T, b *library.Book) *BookDir {
	t.Helper()
	return NewBookDir(util.NewTestFS(t), nil, func(int64, library.Edits) (*library.Book, error) { return nil, nil }, b)
}

func TestBookDirListing(t *testing.T) {
	fields := []string{
		"authors", "contributors", "description", "id", "identifiers", "language",
		"pubdate", "publisher", "rating", "rights", "series", "series_index", "status",
		"subjects", "tags", "title",
	}

	for _, tc := range []struct {
		name     string
		manifest string
		extra    []string
	}{
		{"with a cover", "", []string{"cover.jpg"}},
		{"without", epubtest.ChapterOnlyManifest, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opf := epubtest.Pkg{
				Meta:     "<dc:title>Title</dc:title><dc:creator>Author</dc:creator>",
				Manifest: tc.manifest,
			}.EPUB3()
			b := libtest.Book(t, libtest.Seed{ID: 1, Epub: epubOf(t, opf)})

			want := append([]string{"Title - Author.epub"}, fields...)
			want = append(want, tc.extra...)
			slices.Sort(want)

			if got := fstest.ChildNames(newTestBookDir(t, b)); !slices.Equal(got, want) {
				t.Errorf("children = %q, want %q", got, want)
			}
		})
	}
}

// The rendering, including the sort: a map has no order, and a file that
// shuffles between reads is no use to a diff.
func TestBookDirIdentifiersFile(t *testing.T) {
	// isbn-a sorts after isbn by scheme but before it by rendered line, since
	// "=" sorts after "-". Both come out of one ONIX code list, so this pair is
	// what tells the two orderings apart.
	opf := epubtest.EPUB3(epubtest.Metas(
		`<dc:identifier id="pub-id">urn:uuid:a1b2c3d4</dc:identifier>`,
		`<dc:identifier id="i">urn:isbn:9780123456789</dc:identifier>`,
		`<dc:identifier id="d">10.1234/beta</dc:identifier>`,
		`<meta refines="#d" property="identifier-type">doi</meta>`,
		`<dc:identifier id="a">10.978.12345/99990</dc:identifier>`,
		`<meta refines="#a" property="identifier-type">isbn-a</meta>`,
	))
	d := newTestBookDir(t, libtest.Book(t, libtest.Seed{ID: 1, Epub: epubOf(t, opf)}))

	want := "doi=10.1234/beta\nisbn=9780123456789\nisbn-a=10.978.12345/99990\nuuid=a1b2c3d4\n"
	if got := readChild(t, d, "identifiers"); got != want {
		t.Errorf("identifiers = %q, want %q", got, want)
	}

	// A book with no identifiers still gets the file, the way an unset pubdate
	// does, so a client never has to tell "no identifiers" from "no such file".
	empty := newTestBookDir(t, libtest.Book(t, libtest.Seed{
		ID: 2, Epub: epubOf(t, epubtest.EPUB3(`<dc:identifier id="pub-id"></dc:identifier>`)),
	}))
	if got := readChild(t, empty, "identifiers"); got != "\n" {
		t.Errorf("identifiers with none = %q, want a lone newline", got)
	}
}

// readChild opens a child file and reads it whole, the way a client cat'ing it
// would.
func readChild(t *testing.T, d *BookDir, name string) string {
	t.Helper()
	return fstest.Fid(t, fstest.ChildAs[fs.File](t, d, name), 1).Get(proto.Mode(0), 4096)
}
