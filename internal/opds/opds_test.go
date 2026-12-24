package opds_test

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/opds"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type fakeLibrary struct {
	books []*library.Book
}

func (f *fakeLibrary) Search(library.Query) ([]*library.Book, error) { return f.books, nil }
func (f *fakeLibrary) Get(int64) (*library.Book, error)              { return nil, library.ErrBookNotFound }

func (f *fakeLibrary) Content(int64) (library.Reader, error) { return nil, library.ErrBookNotFound }

func (f *fakeLibrary) Authors() ([]library.Facet, error) {
	return []library.Facet{{Name: "Author", Count: len(f.books)}}, nil
}
func (f *fakeLibrary) Series() ([]library.Facet, error) { return nil, nil }
func (f *fakeLibrary) Tags() ([]library.Facet, error) {
	return []library.Facet{{Name: "scifi", Count: len(f.books)}}, nil
}

type atomFeed struct {
	Links []struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
	} `xml:"link"`
	Entries []struct {
		Title string `xml:"title"`
		Link  struct {
			Href string `xml:"href,attr"`
		} `xml:"link"`
	} `xml:"entry"`
	TotalResults int `xml:"totalResults"`
	ItemsPerPage int `xml:"itemsPerPage"`
	StartIndex   int `xml:"startIndex"`
}

func (f atomFeed) href(rel string) string {
	for _, l := range f.Links {
		if l.Rel == rel {
			return l.Href
		}
	}

	return ""
}

func getFeed(t *testing.T, u string) (atomFeed, *url.URL) {
	t.Helper()

	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %s", u, resp.Status)
	}

	var feed atomFeed
	if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
		t.Fatalf("decoding %s: %v", u, err)
	}

	return feed, resp.Request.URL
}

func openLibrary(t *testing.T) *library.Library {
	t.Helper()

	dir := t.TempDir()

	lib, err := library.Open(library.Config{Root: dir + "/lib", InboxTemp: dir + "/tmp", IndexPath: dir + "/index.db"})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { lib.Close() })

	return lib
}

func ingest(t *testing.T, lib *library.Library, data []byte) *library.Book {
	t.Helper()

	h, err := lib.CreateIngest("")
	if err == nil {
		_, err = h.WriteAt(data, 0)
	}

	if err != nil {
		t.Fatal(err)
	}

	b, err := h.Ingest()
	if err != nil {
		t.Fatal(err)
	}

	return b
}

func TestPagination(t *testing.T) {
	b := ingest(t, openLibrary(t), epubtest.Bytes(epubtest.Simple("Book 001", "Author"), nil))

	const total = 53

	server := httptest.NewServer(opds.NewHandler(&fakeLibrary{books: slices.Repeat([]*library.Book{b}, total)}, ""))
	defer server.Close()

	for _, path := range []string{"/opds/feed/all", "/opds/feed/tag?value=scifi"} {
		t.Run(path, func(t *testing.T) {
			first, reqURL := getFeed(t, server.URL+path)

			if len(first.Entries) != 50 {
				t.Fatalf("first page = %d entries, want 50", len(first.Entries))
			}

			if first.TotalResults != total || first.ItemsPerPage != 50 || first.StartIndex != 1 {
				t.Errorf("first page counters total=%d perPage=%d start=%d, want %d 50 1",
					first.TotalResults, first.ItemsPerPage, first.StartIndex, total)
			}

			next := first.href("next")
			if next == "" {
				t.Fatal("no next link on a feed with more pages")
			}

			nextURL, err := url.Parse(next)
			if err != nil {
				t.Fatal(err)
			}

			nextURL = reqURL.ResolveReference(nextURL)

			if strings.HasPrefix(path, "/opds/feed/tag") {
				if got := nextURL.Query().Get("value"); got != "scifi" {
					t.Errorf("next link dropped value: %s", nextURL)
				}
			}

			second, _ := getFeed(t, nextURL.String())

			if len(second.Entries) != 3 {
				t.Errorf("second page = %d entries, want 3", len(second.Entries))
			}

			if second.TotalResults != total || second.ItemsPerPage != 50 || second.StartIndex != 51 {
				t.Errorf("second page counters total=%d perPage=%d start=%d, want %d 50 51",
					second.TotalResults, second.ItemsPerPage, second.StartIndex, total)
			}

			if second.href("next") != "" {
				t.Errorf("last page advertises a next page: %s", second.href("next"))
			}
		})
	}
}

type facetedLibrary struct {
	books     []*library.Book
	authors   []library.Facet
	series    []library.Facet
	tags      []library.Facet
	listErr   error
	searchErr error
	lastQuery library.Query
}

func (f *facetedLibrary) Search(q library.Query) ([]*library.Book, error) {
	f.lastQuery = q

	if f.searchErr != nil {
		return nil, f.searchErr
	}

	return f.books, nil
}

func (f *facetedLibrary) Get(int64) (*library.Book, error) { return nil, library.ErrBookNotFound }
func (f *facetedLibrary) Content(int64) (library.Reader, error) {
	return nil, library.ErrBookNotFound
}

func (f *facetedLibrary) Authors() ([]library.Facet, error) {
	return f.authors, f.listErr
}
func (f *facetedLibrary) Series() ([]library.Facet, error) { return f.series, f.listErr }
func (f *facetedLibrary) Tags() ([]library.Facet, error)   { return f.tags, f.listErr }

func getBody(t *testing.T, u string) string {
	t.Helper()

	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %s\n%s", u, resp.Status, body)
	}

	return string(body)
}

func TestNavCountsAndFilters(t *testing.T) {
	b := ingest(t, openLibrary(t), epubtest.Bytes(epubtest.Simple("Book 001", "Author"), nil))

	fl := &facetedLibrary{
		books:   []*library.Book{b},
		authors: []library.Facet{{Name: "Zero", Count: 0}, {Name: "One", Count: 1}, {Name: "Many", Count: 2}},
		tags:    []library.Facet{{Name: "scifi", Count: 1}},
	}
	server := httptest.NewServer(opds.NewHandler(fl, ""))

	defer server.Close()

	nav := getBody(t, server.URL+"/opds/feed/author")
	for _, want := range []string{"<title>One</title>", "<content type=\"text\">1 book</content>", "<title>Many</title>", "<content type=\"text\">2 books</content>"} {
		if !strings.Contains(nav, want) {
			t.Errorf("author nav lacks %q:\n%s", want, nav)
		}
	}

	if strings.Contains(nav, "0 books") || strings.Count(nav, "<content ") != 2 {
		t.Errorf("zero-count entry has content:\n%s", nav)
	}

	feed := getBody(t, server.URL+"/opds/feed/author?value=One")
	if len(fl.lastQuery.Authors) != 1 || fl.lastQuery.Authors[0] != "One" || !strings.Contains(feed, "<title>Book 001</title>") || !strings.Contains(feed, "<title>One</title>") {
		t.Errorf("author feed query %+v:\n%s", fl.lastQuery, feed)
	}

	found := getBody(t, server.URL+"/opds/search?author=Author")
	if len(fl.lastQuery.Authors) != 1 || fl.lastQuery.Authors[0] != "Author" || !strings.Contains(found, "<title>Book 001</title>") {
		t.Errorf("author search query %+v:\n%s", fl.lastQuery, found)
	}

	resp, err := http.Get(server.URL + "/opds/search?q=%20")
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("empty search: %s", resp.Status)
	}

	fl.listErr = errors.New("broken")

	resp, err = http.Get(server.URL + "/opds/feed/author")
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("facet failure: %s", resp.Status)
	}

	fl.listErr = nil
	fl.searchErr = errors.New("broken")

	for _, u := range []string{"/opds/feed/all", "/opds/search?q=x"} {
		resp, err := http.Get(server.URL + u)
		if err != nil {
			t.Fatal(err)
		}

		resp.Body.Close()

		if resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("search failure %s: %s", u, resp.Status)
		}
	}
}

func TestPublicationContentAndCover(t *testing.T) {
	lib := openLibrary(t)

	opf := epubtest.OPF("3.0", `<dc:identifier>urn:isbn:9780000000002</dc:identifier>
<dc:title>Rich</dc:title><dc:creator>Ann</dc:creator>
<dc:language>en</dc:language><dc:date>2001-02-03</dc:date>
<dc:publisher>Pub</dc:publisher><dc:rights>CC0</dc:rights>
<dc:subject>s1</dc:subject>
<meta property="belongs-to-collection" id="s">Saga</meta>
<meta refines="#s" property="collection-type">series</meta>
<meta refines="#s" property="group-position">2.1</meta>`)
	data := epubtest.Bytes(opf, nil)
	b := ingest(t, lib, data)

	tags := []string{"scifi"}

	if _, _, err := lib.Update(b.ID(), func(*library.Book) *library.Edits {
		return &library.Edits{Tags: &tags}
	}); err != nil {
		t.Fatal(err)
	}

	const base = "http://example.com///"

	server := httptest.NewServer(opds.NewHandler(lib, base))

	defer server.Close()

	feed := getBody(t, server.URL+"/opds/feed/all")
	for _, want := range []string{
		"<title>Rich</title>",
		"<dcterms:issued>2001-02-03</dcterms:issued>",
		"<dcterms:language>en</dcterms:language>",
		"<rights>CC0</rights>",
		`term="scifi"`,
		`rel="http://opds-spec.org/image"`,
		"href=\"/opds/cover/",
		"href=\"/opds/content/",
		"urn:isbn:9780000000002",
		"<dcterms:publisher>Pub</dcterms:publisher>",
	} {
		if !strings.Contains(feed, want) {
			t.Errorf("feed lacks %q:\n%s", want, feed)
		}
	}

	nav := getBody(t, server.URL+"/opds/feed/tag")
	if !strings.Contains(nav, ">1 book<") || !strings.Contains(nav, "<id>urn:ebookfs:feed:tag</id>") {
		t.Errorf("tag nav lacks singular count or id:\n%s", nav)
	}

	search := getBody(t, server.URL+"/opds/opensearch.xml")
	if !strings.Contains(search, "http://example.com/opds/search") || strings.Contains(search, "example.com///") {
		t.Errorf("opensearch base not trimmed:\n%s", search)
	}

	contentURL := server.URL + "/opds/content/" + strconv.FormatInt(b.ID(), 10) + "/x.epub"

	resp, err := http.Get(contentURL)
	if err != nil {
		t.Fatal(err)
	}

	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK || !bytes.Equal(body, data) ||
		resp.Header.Get("Content-Type") != "application/epub+zip" ||
		!strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("content: %s type=%q disp=%q len=%d", resp.Status, resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"), len(body))
	}

	req, _ := http.NewRequest(http.MethodGet, contentURL, nil)
	req.Header.Set("Range", "bytes=0-1")

	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusPartialContent || !bytes.Equal(body, []byte("PK")) {
		t.Errorf("range: %s %q", resp.Status, body)
	}

	coverURL := server.URL + "/opds/cover/" + strconv.FormatInt(b.ID(), 10)

	resp, err = http.Get(coverURL)
	if err != nil {
		t.Fatal(err)
	}

	cover, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" || len(cover) == 0 {
		t.Errorf("cover: %s type=%q len=%d", resp.Status, resp.Header.Get("Content-Type"), len(cover))
	}

	for _, u := range []string{server.URL + "/opds/content/999/x.epub", server.URL + "/opds/cover/999"} {
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}

		resp.Body.Close()

		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: %s", u, resp.Status)
		}
	}
}

type fakeReader struct {
	data     []byte
	coverErr error
}

func (r *fakeReader) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(r.data)) {
		return 0, io.EOF
	}

	n := copy(p, r.data[off:])

	return n, nil
}

func (r *fakeReader) Close() error { return nil }

func (r *fakeReader) Cover() ([]byte, error) {
	if r.coverErr != nil {
		return nil, r.coverErr
	}

	return r.data, nil
}

type contentLibrary struct {
	book       *library.Book
	contentErr error
	reader     library.Reader
}

func (c *contentLibrary) Search(library.Query) ([]*library.Book, error) { return nil, nil }
func (c *contentLibrary) Get(id int64) (*library.Book, error) {
	if id != c.book.ID() {
		return nil, library.ErrBookNotFound
	}

	return c.book, nil
}

func (c *contentLibrary) Content(int64) (library.Reader, error) {
	return c.reader, c.contentErr
}
func (c *contentLibrary) Authors() ([]library.Facet, error) { return nil, nil }
func (c *contentLibrary) Series() ([]library.Facet, error)  { return nil, nil }
func (c *contentLibrary) Tags() ([]library.Facet, error)    { return nil, nil }

func TestContentAndCoverErrors(t *testing.T) {
	b := ingest(t, openLibrary(t), epubtest.Bytes(epubtest.Simple("Book", "Author"), nil))

	cl := &contentLibrary{book: b, contentErr: errors.New("boom")}
	server := httptest.NewServer(opds.NewHandler(cl, ""))

	defer server.Close()

	for _, u := range []string{"/opds/content/" + strconv.FormatInt(b.ID(), 10) + "/x.epub", "/opds/cover/" + strconv.FormatInt(b.ID(), 10)} {
		resp, err := http.Get(server.URL + u)
		if err != nil {
			t.Fatal(err)
		}

		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(string(body), "internal error") {
			t.Errorf("GET %s: %s %q", u, resp.Status, body)
		}
	}

	cl.contentErr = nil
	cl.reader = &fakeReader{coverErr: library.ErrNoCover}

	resp, err := http.Get(server.URL + "/opds/cover/" + strconv.FormatInt(b.ID(), 10))
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing cover: %s", resp.Status)
	}
}

func TestRootMediaTypes(t *testing.T) {
	fl := &facetedLibrary{}
	server := httptest.NewServer(opds.NewHandler(fl, ""))

	defer server.Close()

	root := getBody(t, server.URL+"/opds")
	if !strings.Contains(root, `href="/opds/feed/all"`) || !strings.Contains(root, `href="/opds/feed/author"`) ||
		strings.Count(root, "kind=acquisition") < 1 || strings.Count(root, "kind=navigation") < 1 {
		t.Errorf("root media types:\n%s", root)
	}
}

// A facet value reaches its feed's href verbatim. A slash and a space each
// broke the link when the value was a path segment.
func TestFacetLinksRoundTripAwkwardNames(t *testing.T) {
	lib := openLibrary(t)
	b := ingest(t, lib, epubtest.Bytes(epubtest.Simple("Either/Or", "Søren Kierkegaard"), nil))
	ingest(t, lib, epubtest.Bytes(epubtest.Simple("Fear and Trembling", "Søren Kierkegaard"), nil))

	if _, err := lib.Edit(b.ID(), library.Edits{Tags: &[]string{"moral philosophy/ethics"}}); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(opds.NewHandler(lib, ""))
	defer server.Close()

	nav, navURL := getFeed(t, server.URL+"/opds/feed/tag")
	if len(nav.Entries) != 1 || nav.Entries[0].Title != "moral philosophy/ethics" {
		t.Fatalf("tag listing %+v", nav.Entries)
	}

	link, err := url.Parse(nav.Entries[0].Link.Href)
	if err != nil {
		t.Fatal(err)
	}

	books, _ := getFeed(t, navURL.ResolveReference(link).String())
	if len(books.Entries) != 1 || books.Entries[0].Title != "Either/Or" {
		t.Errorf("books behind the tag %+v", books.Entries)
	}
}

// An author with no books gets an empty feed, since the catalog cannot tell
// a name with no books from one nobody has filed.
func TestUnknownAuthorIsAnEmptyFeed(t *testing.T) {
	lib := openLibrary(t)
	ingest(t, lib, epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil))

	server := httptest.NewServer(opds.NewHandler(lib, ""))
	defer server.Close()

	if feed, _ := getFeed(t, server.URL+"/opds/feed/author?value=Nobody"); len(feed.Entries) != 0 {
		t.Errorf("entries %+v, want none", feed.Entries)
	}
}

// Real epubs carry partial dates, and calibre writes a zoneless datetime. A
// date in none of these shapes is left out.
func TestIssuedDateShapes(t *testing.T) {
	lib := openLibrary(t)
	want := map[string]string{
		"2010-05-17T08:30:00": "2010-05-17", "2010-05-17": "2010-05-17", "2010-05": "2010-05-01", "2010": "2010-01-01", "May 2010": "",
	}

	for date := range want {
		opf := epubtest.OPF("3.0", "<dc:title>"+date+"</dc:title><dc:creator>A</dc:creator><dc:date>"+date+"</dc:date>")
		ingest(t, lib, epubtest.Bytes(opf, nil))
	}

	server := httptest.NewServer(opds.NewHandler(lib, ""))
	defer server.Close()

	var feed struct {
		Entries []struct {
			Title  string `xml:"title"`
			Issued string `xml:"issued"`
		} `xml:"entry"`
	}

	if err := xml.Unmarshal([]byte(getBody(t, server.URL+"/opds/feed/all")), &feed); err != nil {
		t.Fatal(err)
	}

	for _, e := range feed.Entries {
		if e.Issued != want[e.Title] {
			t.Errorf("%q issued as %q, want %q", e.Title, e.Issued, want[e.Title])
		}
	}

	if len(feed.Entries) != len(want) {
		t.Errorf("%d entries, want %d", len(feed.Entries), len(want))
	}
}
