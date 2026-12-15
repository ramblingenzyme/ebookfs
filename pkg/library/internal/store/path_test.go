package store

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

// Layout and the names under it read no Store field, so these need no root on
// disk. newStore would create a temp directory none of them touch.
func layoutStore() *Store { return New("") }

func TestLayout(t *testing.T) {
	s := layoutStore()

	for _, tc := range []struct {
		name    string
		authors []book.Author
		title   string
		want    string
	}{
		{
			"single author",
			[]book.Author{{Name: "Alice"}},
			"My Title",
			"Alice/My Title (1)/My Title - Alice.epub",
		},
		{
			"two authors",
			[]book.Author{{Name: "Alice"}, {Name: "Bob"}},
			"The Title",
			"Alice & Bob/The Title (1)/The Title - Alice & Bob.epub",
		},
		{"nil authors", nil, "No Author", "Unknown/No Author (1)/No Author.epub"},
		{"empty authors", []book.Author{}, "No Author", "Unknown/No Author (1)/No Author.epub"},
		{
			"colon in title",
			[]book.Author{{Name: "Alice"}},
			"Title: Sub",
			"Alice/Title- Sub (1)/Title- Sub - Alice.epub",
		},
		{
			"slash in author",
			[]book.Author{{Name: "Alice/Author"}},
			"Title",
			"Alice-Author/Title (1)/Title - Alice-Author.epub",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.Layout(tc.authors, tc.title, 1, book.FormatEPUB).Path; got != tc.want {
				t.Errorf("Path = %q, want %q", got, tc.want)
			}
		})
	}
}

// A '/' in a title or an author name cannot split a library directory in two.
// An author name is read verbatim from the epub, so ".." is a value a file
// can carry, and filepath.Join would walk it out of the library root. "."
// collapses into the root instead. PathSafe prevents both.
func TestLayoutKeepsEachComponentInOneDirectory(t *testing.T) {
	s := layoutStore()

	for _, tc := range []struct {
		name    string
		authors []book.Author
		title   string
		id      int64
		wantDir string // empty means check escape properties instead
	}{
		{
			"slash",
			[]book.Author{{Name: "AC/DC"}},
			"Either/Or", 7,
			filepath.Join("AC-DC", "Either-Or (7)"),
		},
		{"dotdot", []book.Author{{Name: ".."}}, "Title", 5, ""},
		{"dot", []book.Author{{Name: "."}}, "Title", 5, ""},
		{"ellipsis", []book.Author{{Name: "..."}}, "Title", 5, ""},
		{"space", []book.Author{{Name: " "}}, "Title", 5, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc := s.Layout(tc.authors, tc.title, tc.id, book.FormatEPUB)
			if tc.wantDir != "" {
				if got := filepath.Dir(loc.Path); got != tc.wantDir {
					t.Errorf("directory = %q, want %q", got, tc.wantDir)
				}

				return
			}

			if strings.HasPrefix(loc.Path, ".") || strings.Contains(loc.Path, ".."+string(filepath.Separator)) {
				t.Errorf("Path %q leaves the library root", loc.Path)
			}

			if got := len(strings.Split(filepath.Dir(loc.Path), string(filepath.Separator))); got != 2 {
				t.Errorf("directory %q, want exactly two components", filepath.Dir(loc.Path))
			}
		})
	}
}

// Each CJK character is three UTF-8 bytes, so 100 of them overrun NAME_MAX
// with a cut that lands mid-character unless it backs up.
func TestLayoutFitsEachComponentInNameMax(t *testing.T) {
	s := layoutStore()
	title := strings.Repeat("書", 100) + "x"
	authors := []book.Author{{Name: strings.Repeat("작", 60)}, {Name: strings.Repeat("a", 100)}}

	loc := s.Layout(authors, title, 12345, book.FormatEPUB)

	for c := range strings.SplitSeq(loc.Path, string(filepath.Separator)) {
		if len(c) > nameMax || !utf8.ValidString(c) {
			t.Errorf("component %q: %d bytes, valid UTF-8 %v", c, len(c), utf8.ValidString(c))
		}
	}

	if id, ok := IDFromPath(filepath.Dir(loc.Path)); !ok || id != 12345 {
		t.Errorf("IDFromPath(%q) = (%d, %v), want 12345", filepath.Dir(loc.Path), id, ok)
	}

	if !strings.HasSuffix(loc.Path, ".epub") {
		t.Errorf("Path %q lost its extension", loc.Path)
	}
}

func TestFitNameKeepsANameThatFits(t *testing.T) {
	stem := strings.Repeat("a", nameMax-len(".epub"))
	if got := fitName(stem, ".epub"); got != stem+".epub" {
		t.Errorf("fitName cut a %d-byte name", len(stem)+len(".epub"))
	}
}

// The inverse of canonicalDir's " (id)" suffix. It is the only way to recover a
// book's id when meta.toml cannot be parsed, so it has to reject anything it is
// not certain about rather than guess.
func TestIDFromPath(t *testing.T) {
	tests := []struct {
		path string
		want int64
		ok   bool
	}{
		// The three layouts this project has used.
		{"Alice/Test Title (1)", 1, true},
		{"Alice & Bob/Test Title (42)", 42, true},
		{"Smith, Alice/Test Title (7)", 7, true},
		// A title that itself ends in parentheses: the last group wins.
		{"Alice/Test Title (Annotated) (9)", 9, true},
		// Nothing to read.
		{"Alice/Test Title", 0, false},
		{"Alice", 0, false},
		{"", 0, false},
		// Present but not a usable id.
		{"Alice/Test Title ()", 0, false},
		{"Alice/Test Title (abc)", 0, false},
		{"Alice/Test Title (0)", 0, false},
		{"Alice/Test Title (-3)", 0, false},
		// Unclosed or malformed.
		{"Alice/Test Title (12", 0, false},
		{"Alice/(5)", 0, false},
	}
	for _, tc := range tests {
		got, ok := IDFromPath(tc.path)
		if got != tc.want || ok != tc.ok {
			t.Errorf("IDFromPath(%q) = (%d, %v), want (%d, %v)", tc.path, got, ok, tc.want, tc.ok)
		}
	}
}
