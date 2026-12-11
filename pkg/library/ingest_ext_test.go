package library_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/pdftest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func TestIngestDuplicateRule(t *testing.T) {
	for _, tc := range []struct {
		name          string
		firstTitle    string
		firstAuthors  []string
		secondTitle   string
		secondAuthors []string
		want          error
	}{
		{
			name:          "author order is ignored",
			firstTitle:    "Good Omens",
			firstAuthors:  []string{"Neil Gaiman", "Terry Pratchett"},
			secondTitle:   "Good Omens",
			secondAuthors: []string{"Terry Pratchett", "Neil Gaiman"},
			want:          library.ErrDuplicate,
		},
		{
			name:          "another author is another book",
			firstTitle:    "Selected Poems",
			firstAuthors:  []string{"Alice"},
			secondTitle:   "Selected Poems",
			secondAuthors: []string{"Bob"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lib := openTestLibrary(t)
			ingestTestEpub(t, lib, buildTestEpub(t, tc.firstTitle, tc.firstAuthors...))

			if _, err := tryIngest(t, lib, buildTestEpub(t, tc.secondTitle, tc.secondAuthors...)); !errors.Is(err, tc.want) {
				t.Fatalf("second ingest err = %v, want %v", err, tc.want)
			}
		})
	}
}

// A repeat fails the index's (book, entry) join-table keys. A repeated author
// also names the directory twice, so the directory moved whenever an edit took
// its authors from the index instead of the file.
func TestIngestKeepsTheFirstOfRepeatedEntries(t *testing.T) {
	lib := openTestLibrary(t)
	path := epubtest.Build(t, epubtest.EPUB3(`    <dc:title>Echo</dc:title>
    <dc:creator>Ann Author</dc:creator>
    <dc:creator>Ann Author</dc:creator>
    <dc:subject>Fiction</dc:subject>
    <dc:subject>Fiction</dc:subject>
    <dc:contributor id="c1">Ed Editor</dc:contributor>
    <meta refines="#c1" property="role" scheme="marc:relators">edt</meta>
    <dc:contributor id="c2">Ed Editor</dc:contributor>
    <meta refines="#c2" property="role" scheme="marc:relators">edt</meta>`))

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	got := ingestTestEpub(t, lib, data)
	if a := got.Authors(); len(a) != 1 || a[0].Name != "Ann Author" {
		t.Errorf("authors = %v, want Ann Author once", a)
	}

	if want := []string{"Fiction"}; !slices.Equal(got.Subjects(), want) {
		t.Errorf("subjects = %v, want %v", got.Subjects(), want)
	}

	if want := []library.Contributor{{Name: "Ed Editor", Role: "edt"}}; !slices.Equal(got.Contributors(), want) {
		t.Errorf("contributors = %v, want %v", got.Contributors(), want)
	}

	// A bib edit leaves the creators repeated in the file and reads them back.
	edited, err := lib.Edit(got.ID(), library.Edits{Title: new("Echo Two")})
	if err != nil {
		t.Fatalf("Edit: %v", err)
	}

	for _, p := range []string{got.Path(), edited.Path()} {
		if dir, _, _ := strings.Cut(filepath.ToSlash(p), "/"); dir != "Ann Author" {
			t.Errorf("epub path %q, want it under Ann Author/", p)
		}
	}
}

// Not an epub is the one ingest failure the uploader can fix, so it has a
// sentinel.
func TestIngestRejectsAFileThatIsNotAnEpub(t *testing.T) {
	lib := openTestLibrary(t)

	if _, err := tryIngest(t, lib, []byte("this is plainly not a zip archive")); !errors.Is(err, library.ErrUnknownFormat) {
		t.Fatalf("ingest err = %v, want ErrUnknownFormat", err)
	}
}

// Both are zips. Only the one declaring the epub mimetype is a broken epub;
// the other belongs to no format.
func TestIngestTellsABrokenEpubFromAnotherZip(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop []string
		want error
	}{
		{"epub missing its container", []string{"META-INF/container.xml"}, library.ErrInvalidBook},
		{"zip with neither entry", []string{"META-INF/container.xml", epubtest.MimetypePath}, library.ErrUnknownFormat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := slices.DeleteFunc(epubtest.BaseEntries(epubtest.OPF3), func(e epubtest.Entry) bool {
				return slices.Contains(tc.drop, e.Name)
			})

			data, err := os.ReadFile(epubtest.WriteEpub(t, entries))
			if err != nil {
				t.Fatal(err)
			}

			if _, err := tryIngest(t, openTestLibrary(t), data); !errors.Is(err, tc.want) {
				t.Fatalf("ingest err = %v, want %v", err, tc.want)
			}
		})
	}
}

// Catches a field forgotten in translation between parse, index and query.
func TestIngestPreservesAllMetadataFields(t *testing.T) {
	lib := openTestLibrary(t)

	// Build an EPUB with all metadata fields populated
	epubData := buildFullMetadataEpub(t)
	book := ingestTestEpub(t, lib, epubData)

	// Retrieve the book and verify all fields
	retrieved, err := lib.Get(book.ID())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	// Basic fields
	if retrieved.Title() != "Complete Metadata Test" {
		t.Errorf("Title = %q, want %q", retrieved.Title(), "Complete Metadata Test")
	}

	if retrieved.SortTitle() != "Metadata Test, Complete" {
		t.Errorf("SortTitle = %q, want %q", retrieved.SortTitle(), "Metadata Test, Complete")
	}

	if retrieved.Pubdate() != "2024-03-01" {
		t.Errorf("Pubdate = %q, want %q", retrieved.Pubdate(), "2024-03-01")
	}

	if s := retrieved.Series(); s == nil || s.Name != "Test Series" || s.Index != "2" {
		t.Errorf("Series = %+v, want Test Series at 2", s)
	}

	if retrieved.Language() != "en" {
		t.Errorf("Language = %q, want %q", retrieved.Language(), "en")
	}

	if retrieved.Description() != "A test book with all metadata fields" {
		t.Errorf("Description = %q, want %q", retrieved.Description(), "A test book with all metadata fields")
	}

	// Authors
	authors := retrieved.Authors()
	if len(authors) != 2 {
		t.Fatalf("len(Authors) = %d, want 2", len(authors))
	}

	if authors[0].Name != "First Author" || authors[0].SortName != "Author, First" {
		t.Errorf("Authors[0] = %+v, want First Author sorting as Author, First", authors[0])
	}

	if authors[1].Name != "Second Author" {
		t.Errorf("Authors[1].Name = %q, want %q", authors[1].Name, "Second Author")
	}

	// Publisher
	if retrieved.Publisher() != "Test Publisher" {
		t.Errorf("Publisher = %q, want %q", retrieved.Publisher(), "Test Publisher")
	}

	// Rights
	if retrieved.Rights() != "Copyright 2024 Test" {
		t.Errorf("Rights = %q, want %q", retrieved.Rights(), "Copyright 2024 Test")
	}

	// Subjects
	subjects := retrieved.Subjects()
	wantSubjects := []string{"Fiction", "Testing"}

	if !slices.Equal(subjects, wantSubjects) {
		t.Errorf("Subjects = %v, want %v", subjects, wantSubjects)
	}

	// Contributors
	contributors := retrieved.Contributors()
	if len(contributors) != 2 {
		t.Fatalf("len(Contributors) = %d, want 2", len(contributors))
	}

	if contributors[0].Name != "Test Editor" || contributors[0].Role != "edt" {
		t.Errorf("Contributors[0] = %+v, want {Name: Test Editor, Role: edt}", contributors[0])
	}

	if contributors[1].Name != "Test Translator" || contributors[1].Role != "trl" {
		t.Errorf("Contributors[1] = %+v, want {Name: Test Translator, Role: trl}", contributors[1])
	}

	// Identifiers
	ids := retrieved.Identifiers()
	if ids["isbn"] != "978-3-16-148410-0" {
		t.Errorf("Identifiers[isbn] = %q, want %q", ids["isbn"], "978-3-16-148410-0")
	}

	if ids["id"] != "test-uuid-12345" {
		t.Errorf("Identifiers[id] = %q, want %q", ids["id"], "test-uuid-12345")
	}
}

// The title goes into the file, so a rebuild reads back what ingest indexed.
func TestIngestTitlesAPDFThatStatesNone(t *testing.T) {
	for _, tc := range []struct {
		filename string
		info     map[string]string
		want     string
	}{
		{"Vol. 2.PDF", nil, "Vol. 2"},
		{"Vol. 2", nil, "Vol. 2"},
		{"scan0001.pdf", map[string]string{"Title": "(Its Own)"}, "Its Own"},
		{"cairo.pdf", map[string]string{"Title": "(Untitled)"}, "cairo"},
		{"Untitled.pdf", nil, "Untitled"},
	} {
		t.Run(tc.filename, func(t *testing.T) {
			lib := openTestLibrary(t)

			b, err := tryIngestAs(t, lib, tc.filename, pdftest.Bytes(pdftest.Doc{Info: tc.info}))
			if err != nil {
				t.Fatalf("Ingest: %v", err)
			}

			if err := lib.Reindex(); err != nil {
				t.Fatal(err)
			}

			got, err := lib.Get(b.ID())
			if err != nil {
				t.Fatal(err)
			}

			if got.Title() != tc.want || got.Authors()[0].Name != "Unknown" || got.Format() != library.FormatPDF {
				t.Errorf("%q by %v as %s, want %q by Unknown as pdf", got.Title(), got.Authors(), got.Format(), tc.want)
			}

			if want := filepath.Join("Unknown", tc.want+" (1)", tc.want+" - Unknown.pdf"); got.Path() != want {
				t.Errorf("path = %q, want %q", got.Path(), want)
			}
		})
	}
}

func TestIngestRefusesAPDFItCannotTitle(t *testing.T) {
	signed := pdftest.Doc{Catalog: "/AcroForm <</SigFlags 3>>"}

	for name, filename := range map[string]string{
		"no filename to use":    ".pdf",
		"signed, so not edited": "book.pdf",
	} {
		t.Run(name, func(t *testing.T) {
			lib := openTestLibrary(t)
			if _, err := tryIngestAs(t, lib, filename, pdftest.Bytes(signed)); err == nil {
				t.Error("Ingest succeeded")
			}

			if got, err := lib.Search(library.Query{}); err != nil || len(got) != 0 {
				t.Errorf("Search = %v, %v, want no books", got, err)
			}
		})
	}
}

type titleHook struct {
	library.HookBase
	title string
}

func (h titleHook) PreCommit(bib *library.Bib) error {
	bib.Title = h.title
	return nil
}

func TestHookTitlesAnUntitledPDF(t *testing.T) {
	for title, ok := range map[string]bool{"From A Hook": true, "": false} {
		lib := openTestLibrary(t)
		if err := lib.AddHook(titleHook{title: title}); err != nil {
			t.Fatal(err)
		}

		b, err := tryIngestAs(t, lib, "scan.pdf", pdftest.Bytes(pdftest.Doc{}))
		if (err == nil) != ok {
			t.Fatalf("hook titling it %q: err = %v", title, err)
		}

		if ok && b.Title() != title {
			t.Errorf("title = %q, want %q", b.Title(), title)
		}
	}
}

func TestIngestTellsABrokenPDFFromAnUnknownFile(t *testing.T) {
	if _, err := tryIngestAs(t, openTestLibrary(t), "x.pdf", []byte("%PDF-1.7\nnothing")); !errors.Is(err, library.ErrInvalidBook) {
		t.Errorf("err = %v, want ErrInvalidBook", err)
	}
}

// buildFullMetadataEpub creates an EPUB with all metadata fields populated
func buildFullMetadataEpub(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)

	// mimetype must be first and uncompressed
	mt, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := mt.Write([]byte("application/epub+zip")); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{
		"META-INF/container.xml": `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`,
		"content.opf": `<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">test-uuid-12345</dc:identifier>
    <dc:identifier id="isbn">978-3-16-148410-0</dc:identifier>
    <dc:title id="title">Complete Metadata Test</dc:title>
    <meta refines="#title" property="file-as">Metadata Test, Complete</meta>
    <dc:creator id="author1">First Author</dc:creator>
    <meta refines="#author1" property="file-as">Author, First</meta>
    <dc:creator id="author2">Second Author</dc:creator>
    <dc:date>2024-03-01</dc:date>
    <meta property="belongs-to-collection" id="series">Test Series</meta>
    <meta refines="#series" property="collection-type">series</meta>
    <meta refines="#series" property="group-position">2</meta>
    <dc:contributor id="editor">Test Editor</dc:contributor>
    <meta refines="#editor" property="role" scheme="marc:relators">edt</meta>
    <dc:contributor id="translator">Test Translator</dc:contributor>
    <meta refines="#translator" property="role" scheme="marc:relators">trl</meta>
    <dc:language>en</dc:language>
    <dc:publisher>Test Publisher</dc:publisher>
    <dc:rights>Copyright 2024 Test</dc:rights>
    <dc:description>A test book with all metadata fields</dc:description>
    <dc:subject>Fiction</dc:subject>
    <dc:subject>Testing</dc:subject>
  </metadata>
  <manifest>
    <item id="cover" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/>
  </manifest>
</package>`,
		"cover.jpg": "placeholder-cover-bytes",
	}

	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}
