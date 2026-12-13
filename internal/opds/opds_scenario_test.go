// The catalog driven the way an OPDS reader drives it: an HTTP request in, a
// parsed Atom document out, over a real library.
//
// These pin what no single source file holds. A href written into one feed
// routes back to the query it names, and a facet value with a slash or a space
// survives that trip. A cover comes from the original epub, and a download
// keeps the range support a reader resumes on.
package opds

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/libtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type atomFeed struct {
	XMLName xml.Name   `xml:"feed"`
	Title   string     `xml:"title"`
	Links   []atomLink `xml:"link"`
	Entries []struct {
		Title   string     `xml:"title"`
		ID      string     `xml:"id"`
		Content string     `xml:"content"`
		Links   []atomLink `xml:"link"`
		Authors []struct {
			Name string `xml:"name"`
		} `xml:"author"`
		Categories []struct {
			Term string `xml:"term,attr"`
		} `xml:"category"`
	} `xml:"entry"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
	Type string `xml:"type,attr"`
}

func (f atomFeed) href(rel string) string {
	for _, l := range f.Links {
		if l.Rel == rel {
			return l.Href
		}
	}

	return ""
}

func (f atomFeed) titles() []string {
	out := make([]string, len(f.Entries))
	for i, e := range f.Entries {
		out[i] = e.Title
	}

	return out
}

func newCatalog(t *testing.T) (*library.Library, http.Handler) {
	t.Helper()

	lib := libtest.Open(t)

	return lib, NewHandler(lib, "https://books.example.com")
}

func edit(t *testing.T, lib *library.Library, b *library.Book, e library.Edits) *library.Book {
	t.Helper()

	b, err := lib.Edit(b.ID(), e)
	if err != nil {
		t.Fatalf("Edit %d: %v", b.ID(), err)
	}

	return b
}

// ingestPkg ingests pkg with cover as its OEBPS/cover.jpg. util.BuildTestEpub
// cannot leave the cover out, and its placeholder bytes sniff as text.
func ingestPkg(t *testing.T, lib *library.Library, pkg epubtest.Pkg, cover []byte) *library.Book {
	t.Helper()

	entries := epubtest.BaseEntries(pkg.EPUB3())
	for i := range entries {
		if entries[i].Name == "OEBPS/cover.jpg" {
			entries[i].Data = cover
		}
	}

	data, err := os.ReadFile(epubtest.WriteEpub(t, entries))
	if err != nil {
		t.Fatal(err)
	}

	return libtest.IngestEpub(t, lib, data)
}

func dublinCore(title, author string) string {
	return "    <dc:title>" + title + "</dc:title>\n    <dc:creator id=\"c1\">" + author + "</dc:creator>"
}

func jpegBytes(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func idOf(b *library.Book) string { return strconv.FormatInt(b.ID(), 10) }

func contentPathOf(b *library.Book) string {
	return Prefix + "/content/" + idOf(b) + "/" + url.PathEscape(b.Filename())
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

	return w
}

func feed(t *testing.T, h http.Handler, path string) atomFeed {
	t.Helper()
	w := get(t, h, path)
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d, want 200\n%s", path, w.Code, w.Body)
	}

	var f atomFeed
	if err := xml.Unmarshal(w.Body.Bytes(), &f); err != nil {
		t.Fatalf("GET %s: parsing feed: %v\n%s", path, err, w.Body)
	}

	return f
}

// Root renders the kinds table and Feed dispatches on it. A kind wired into
// only one fails here rather than 404ing in a reader app.
func TestEveryKindResolvesThroughToBooks(t *testing.T) {
	lib, h := newCatalog(t)
	b := libtest.Ingest(t, lib, "Dune", "Frank Herbert")
	edit(t, lib, b, library.Edits{Tags: &[]string{"scifi"}, Series: new("Dune"), SeriesIndex: new("1")})

	root := feed(t, h, Prefix+"/")
	// Spelled out rather than read from kinds, to pin the wording and order a
	// reader sees.
	want := []string{"All Books", "Recently Added", "Authors", "Series", "Tags", "Reading Status"}
	if got := root.titles(); !slices.Equal(got, want) {
		t.Errorf("root sections = %v, want %v", got, want)
	}

	if len(root.Entries) != len(kinds) {
		t.Fatalf("root has %d entries, want one per kind (%d)", len(root.Entries), len(kinds))
	}

	for i, k := range kinds {
		e := root.Entries[i]
		if e.Title != k.title {
			t.Errorf("root entry %d = %q, want %q", i, e.Title, k.title)
		}

		sub := feed(t, h, e.Links[0].Href)

		if k.list == nil {
			continue
		}
		// A kind with a listing is one hop further from its books.
		if len(sub.Entries) == 0 {
			t.Errorf("%s: listing is empty", k.id)
			continue
		}

		if code := get(t, h, sub.Entries[0].Links[0].Href).Code; code != http.StatusOK {
			t.Errorf("%s: %s -> status %d, want 200", k.id, sub.Entries[0].Links[0].Href, code)
		}
	}
}

// A slash and a space each broke the href when the value was a path segment.
func TestFacetHrefRoundTripsAwkwardNames(t *testing.T) {
	lib, h := newCatalog(t)
	b := libtest.Ingest(t, lib, "Either/Or", "Søren Kierkegaard")
	edit(t, lib, b, library.Edits{Tags: &[]string{"philosophy/ethics"}})
	libtest.Ingest(t, lib, "Fear and Trembling", "Søren Kierkegaard")

	tags := feed(t, h, Prefix+"/feed/tag")
	if got := tags.titles(); !slices.Equal(got, []string{"philosophy/ethics"}) {
		t.Fatalf("tag listing = %v", got)
	}

	if got := tags.Entries[0].Content; got != "1 book" {
		t.Errorf("count = %q, want %q", got, "1 book")
	}

	books := feed(t, h, tags.Entries[0].Links[0].Href)
	if got := books.titles(); !slices.Equal(got, []string{"Either/Or"}) {
		t.Errorf("books behind the tag = %v", got)
	}
}

func TestEntryCarriesAcquisitionAndMetadata(t *testing.T) {
	lib, h := newCatalog(t)
	b := ingestPkg(t, lib, epubtest.Pkg{Meta: dublinCore("Dune", "Frank Herbert")}, jpegBytes(t))
	b = edit(t, lib, b, library.Edits{Tags: &[]string{"scifi"}})

	all := feed(t, h, Prefix+"/feed/all")
	if len(all.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(all.Entries))
	}

	e := all.Entries[0]
	if want := "urn:ebookfs:book:" + idOf(b); e.ID != want {
		t.Errorf("atom:id = %q, want %q", e.ID, want)
	}

	if len(e.Authors) != 1 || e.Authors[0].Name != "Frank Herbert" {
		t.Errorf("authors = %+v", e.Authors)
	}

	if len(e.Categories) != 1 || e.Categories[0].Term != "scifi" {
		t.Errorf("categories = %+v", e.Categories)
	}

	var acquisition, cover string

	for _, l := range e.Links {
		switch l.Rel {
		case "http://opds-spec.org/acquisition/open-access":
			acquisition = l.Href
			if l.Type != "application/epub+zip" {
				t.Errorf("acquisition type = %q, want %q", l.Type, "application/epub+zip")
			}
		case "http://opds-spec.org/image":
			cover = l.Href
		}
	}

	if want := contentPathOf(b); acquisition != want {
		t.Errorf("acquisition href = %q, want %q", acquisition, want)
	}

	if want := Prefix + "/cover/" + idOf(b); cover != want {
		t.Errorf("cover href = %q, want %q", cover, want)
	}
}

func TestDownloadSupportsRanges(t *testing.T) {
	lib, h := newCatalog(t)
	b := libtest.Ingest(t, lib, "Dune", "Frank Herbert")
	path := contentPathOf(b)

	r, err := lib.Content(b.ID())
	if err != nil {
		t.Fatal(err)
	}

	epub := make([]byte, b.Size())
	_, err = r.ReadAt(epub, 0)
	r.Close()

	if err != nil {
		t.Fatal(err)
	}

	w := get(t, h, path)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", w.Code)
	}

	if !slices.Equal(w.Body.Bytes(), epub) {
		t.Errorf("body is %d bytes, want the %d-byte epub", w.Body.Len(), len(epub))
	}

	if got := w.Header().Get("Content-Type"); got != "application/epub+zip" {
		t.Errorf("content type = %q", got)
	}

	if got := w.Header().Get("Content-Disposition"); !strings.Contains(got, b.Filename()) {
		t.Errorf("content disposition = %q", got)
	}

	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Range", "bytes=2-5")

	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, req)

	if rw.Code != http.StatusPartialContent {
		t.Fatalf("range status %d, want 206", rw.Code)
	}

	if got := rw.Body.Bytes(); !slices.Equal(got, epub[2:6]) {
		t.Errorf("range body = %q, want %q", got, epub[2:6])
	}
}

// The cover is served as the image bytes inside the epub, typed by sniffing
// them.
func TestCoverServedDirectly(t *testing.T) {
	lib, h := newCatalog(t)
	cover := jpegBytes(t)
	b := ingestPkg(t, lib, epubtest.Pkg{Meta: dublinCore("Dune", "Frank Herbert")}, cover)

	w := get(t, h, Prefix+"/cover/"+idOf(b))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", w.Code)
	}

	if got := w.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("content type = %q, want image/jpeg", got)
	}

	if !slices.Equal(w.Body.Bytes(), cover) {
		t.Errorf("body is %d bytes, want the epub's %d-byte cover", w.Body.Len(), len(cover))
	}
}

func TestMissesAre404(t *testing.T) {
	lib, h := newCatalog(t)
	b := ingestPkg(t, lib, epubtest.Pkg{
		Meta:     dublinCore("Dune", "Frank Herbert"),
		Manifest: epubtest.ChapterOnlyManifest,
	}, nil)

	cases := map[string]int{
		Prefix + "/cover/" + idOf(b):    http.StatusNotFound,
		Prefix + "/cover/999":           http.StatusNotFound,
		Prefix + "/content/999/x.epub":  http.StatusNotFound,
		Prefix + "/feed/nonsense":       http.StatusNotFound,
		Prefix + "/feed/all?value=junk": http.StatusNotFound,
	}
	for path, want := range cases {
		if code := get(t, h, path).Code; code != want {
			t.Errorf("GET %s: status %d, want %d", path, code, want)
		}
	}
}

// An author with no books gets an empty feed rather than a 404, since the
// catalog cannot tell it from a name nobody queried.
func TestUnknownAuthorIsAnEmptyFeed(t *testing.T) {
	lib, h := newCatalog(t)
	libtest.Ingest(t, lib, "Dune", "Frank Herbert")

	if got := feed(t, h, Prefix+"/feed/author?value=Nobody").Entries; len(got) != 0 {
		t.Errorf("entries = %d, want none", len(got))
	}
}

// The tag feed's href already carries ?value=, so a next link that dropped the
// query string would page through the whole library instead of the tag.
func TestPaginationLinksTheNextPage(t *testing.T) {
	lib, h := newCatalog(t)
	for i := range pageSize + 3 {
		b := libtest.Ingest(t, lib, fmt.Sprintf("Book %03d", i+1), "Author")
		edit(t, lib, b, library.Edits{Tags: &[]string{"scifi"}})
	}

	for _, path := range []string{Prefix + "/feed/all", Prefix + "/feed/tag?value=scifi"} {
		first := feed(t, h, path)
		if len(first.Entries) != pageSize {
			t.Fatalf("%s: first page = %d entries, want %d", path, len(first.Entries), pageSize)
		}

		next := first.href("next")
		if next == "" {
			t.Fatalf("%s: no next link on a feed with more pages", path)
		}

		second := feed(t, h, next)
		if len(second.Entries) != 3 {
			t.Errorf("%s -> %s: second page = %d entries, want 3", path, next, len(second.Entries))
		}

		if second.href("next") != "" {
			t.Errorf("%s: last page advertises a next page", path)
		}

		if got := second.href("self"); got != next {
			t.Errorf("%s: self on page 2 = %q, want %q", path, got, next)
		}
	}
}

// "Dun" finds "Dune" only as a substring, and "Emma" proves the search filters.
func TestSearchQueriesTitles(t *testing.T) {
	lib, h := newCatalog(t)
	libtest.Ingest(t, lib, "Dune", "Frank Herbert")
	libtest.Ingest(t, lib, "Emma", "Jane Austen")

	results := feed(t, h, Prefix+"/search?q=Dun")
	if got := results.titles(); !slices.Equal(got, []string{"Dune"}) {
		t.Fatalf("results = %v", got)
	}

	w := get(t, h, Prefix+"/opensearch.xml")
	if w.Code != http.StatusOK {
		t.Fatalf("opensearch: status %d", w.Code)
	}

	if want := "https://books.example.com" + Prefix + "/search?q={searchTerms}"; !strings.Contains(w.Body.String(), want) {
		t.Errorf("opensearch template is not %q:\n%s", want, w.Body)
	}
}
