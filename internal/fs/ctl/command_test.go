package ctl

import (
	"errors"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func TestParseCommand(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		cmd     string
		args    []string
		wantErr string
	}{
		{"simple", "status 1 read", "status", []string{"1", "read"}, ""},
		{"quoted arg", `tag add 1 "science fiction"`, "tag", []string{"add", "1", "science fiction"}, ""},
		{"unterminated quote", `tag add 1 "oops`, "", nil, "unterminated"},
		{"empty", "", "", nil, "empty command"},
		{"just spaces", "   ", "", nil, "empty command"},
		{"multiple quotes", `rename author "A B" "C D"`, "rename", []string{"author", "A B", "C D"}, ""},
		{"tabs as separators", "tag\tadd\t1", "tag", []string{"add", "1"}, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd, args, err := parseCommand(tc.input)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatal("expected error")
				}

				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("err = %q, want contains %q", err, tc.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if cmd != tc.cmd {
				t.Errorf("cmd = %q, want %q", cmd, tc.cmd)
			}

			if len(args) != len(tc.args) {
				t.Fatalf("args len = %d, want %d: %v", len(args), len(tc.args), args)
			}

			for i, a := range args {
				if a != tc.args[i] {
					t.Errorf("args[%d] = %q, want %q", i, a, tc.args[i])
				}
			}
		})
	}
}

func TestParseIdList(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantIDs []int64
		wantErr bool
	}{
		{"single", "42", []int64{42}, false},
		{"comma-separated", "1,2,3", []int64{1, 2, 3}, false},
		{"space-separated", "1 2 3", []int64{1, 2, 3}, false},
		{"mixed", "1, 2, 3", []int64{1, 2, 3}, false},
		{"negative", "-1", []int64{-1}, false},
		{"invalid", "abc", nil, true},
		{"empty", "", nil, true},
		{"only spaces", "   ", nil, true},
		{"trailing comma", "1,2,", []int64{1, 2}, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q, err := parseIdList(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Error("expected error")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if len(q.IDs) != len(tc.wantIDs) {
				t.Fatalf("IDs = %v, want %v", q.IDs, tc.wantIDs)
			}

			for i, id := range tc.wantIDs {
				if q.IDs[i] != id {
					t.Errorf("IDs[%d] = %d, want %d", i, q.IDs[i], id)
				}
			}
		})
	}
}

func TestFormatResult(t *testing.T) {
	tests := []struct {
		name string
		verb string
		ok   int64
		skip int64
		errs []string
		want []string
	}{
		{"affected", "tagged", 5, 0, nil, []string{"ok: 5 books tagged"}},
		{"none", "tagged", 0, 0, nil, []string{"ok: no books tagged"}},
		{"none with errors", "tagged", 0, 0, []string{"book 1: bad"}, []string{"error: no books tagged"}},
		{"skipped", "deleted", 3, 2, nil, []string{"2 skipped"}},
		{"errors listed", "edited", 1, 0, []string{"book 5: nope", "book 7: bad"}, []string{"errors: 2 book(s)", "book 5: nope"}},
		{"all errors", "tagged", 0, 0, []string{"book 1: nope", "book 2: bad"}, []string{"error:"}},
		{"mixed", "edited", 5, 2, []string{"book 3: bad"}, []string{"ok: 5 books edited", "2 skipped", "errors: 1"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := formatResult(tc.verb, tc.ok, tc.skip, tc.errs)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("got %q, want contains %q", got, w)
				}
			}
		})
	}
}

func TestBookError(t *testing.T) {
	tests := []struct {
		id   int64
		err  error
		want string
	}{
		{42, library.ErrBookNotFound, "book 42: not found"},
		{1, errors.New("book 1: disk full"), "book 1: disk full"},
		{9, errors.New("io error"), "book 9: io error"},
	}
	for _, tc := range tests {
		if got := bookError(tc.id, tc.err); got != tc.want {
			t.Errorf("bookError(%d, %v) = %q, want %q", tc.id, tc.err, got, tc.want)
		}
	}
}

func TestDispatch(t *testing.T) {
	x := &executor{}
	// Unknown command.
	if got := x.dispatch("nonexistent", nil); !strings.Contains(got, "unknown command") {
		t.Errorf("unknown cmd = %q", got)
	}
	// Known command, wrong arity.
	if got := x.dispatch("set-status", []string{"only-one"}); !strings.Contains(got, "usage:") {
		t.Errorf("wrong arity = %q", got)
	}
}

func TestIdsOnly(t *testing.T) {
	tests := []struct {
		name string
		q    library.Query
		want bool
	}{
		{"ids only", library.Query{IDs: []int64{1, 2}}, true},
		{"multi filter", library.Query{IDs: []int64{1}, Status: library.StatusFilter{"read"}}, false},
		{"empty means all", library.Query{}, false},
		{"ids plus order", library.Query{IDs: []int64{1}, Order: library.OrderRating}, true},
		{"ids plus limit", library.Query{IDs: []int64{1}, Limit: 5}, true},
		{"ids plus exact titles", library.Query{IDs: []int64{1}, Titles: library.TitleFilter{Exact: true}}, true},
		{"ids plus title terms", library.Query{IDs: []int64{1}, Titles: library.TitleFilter{Terms: []string{"x"}}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := idsOnly(tc.q); got != tc.want {
				t.Errorf("idsOnly = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCommandsWithLib(t *testing.T) {
	tests := []struct {
		name string
		fn   func(*executor, []string) string
		args []string
		want []string
	}{
		{"delete ok", deleteBook, []string{"42"}, []string{"ok:"}},
		{"delete bad id", deleteBook, []string{"abc"}, []string{"error"}},
		{"rename tag", renameTag, []string{"old", ""}, []string{"renamed", "error"}},
		{"set status", setStatus, []string{"read", "*"}, []string{"no books", "error"}},
		{"rename author", renameAuthor, []string{"Old", "New"}, []string{"renamed", "no"}},
		{"rename author empty new", renameAuthor, []string{"Old", ""}, []string{"error"}},
		{"rename series", renameSeries, []string{"Old", "New"}, []string{"renamed", "no"}},
		{"remove tag", removeTag, []string{"tag", "1"}, []string{"edited", "no", "error"}},
		{"add tag bad spec", addTag, []string{"tag", ""}, []string{"error"}},
		{"set rating bad spec", setRating, []string{"3.5", ""}, []string{"error"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			x := &executor{lib: &fakeLib{}}
			got := tc.fn(x, tc.args)

			for _, w := range tc.want {
				if strings.Contains(got, w) {
					return
				}
			}

			t.Errorf("got %q, want one of %v", got, tc.want)
		})
	}
}

func TestExecute(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"empty", "", []string{"error"}},
		{"unknown", "nonexistent arg1", []string{"unknown command"}},
		{"delete valid", "delete 42", []string{"deleted"}},
		{"delete known", "delete 7", []string{"ok:"}},
		{"delete bad id", "delete notanumber", []string{"error"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			x := &executor{lib: &fakeLib{}, cmdLog: NewCommandLog(10)}
			got := x.execute(tc.input)

			for _, w := range tc.want {
				if strings.Contains(got, w) {
					return
				}
			}

			t.Errorf("got %q, want one of %v", got, tc.want)
		})
	}
}

// fakeLib implements ctl's Library with empty results.
type fakeLib struct{}

func (l *fakeLib) Search(library.Query) ([]*library.Book, error) { return nil, nil }
func (l *fakeLib) Update(int64, func(*library.Book) *library.Edits) (*library.Book, bool, error) {
	return nil, false, library.ErrBookNotFound
}
func (l *fakeLib) Delete(int64) error { return nil }
