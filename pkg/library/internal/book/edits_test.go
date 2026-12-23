package book

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/testing/filltest"
)

func TestHasBibEdits(t *testing.T) {
	tests := []struct {
		e    Edits
		want bool
	}{
		{Edits{Status: new("read")}, false},
		{Edits{Rating: new(float64(4))}, false},
		{Edits{Tags: new([]string{"x"})}, false},
		{Edits{Cover: &[]byte{1, 2, 3}}, false},
		{Edits{Title: new("X")}, true},
		{Edits{Authors: new([]Author{{Name: "X"}})}, true},
	}
	for _, tc := range tests {
		if got := tc.e.HasBibEdits(); got != tc.want {
			t.Errorf("HasBibEdits(%+v) = %v, want %v", tc.e, got, tc.want)
		}
	}
}

// A format that cannot write a field missing from both accepts it, then loses it.
func TestEveryEditFieldIsCoreOrOptional(t *testing.T) {
	core := []string{
		"Title", "Authors", "Series", "SeriesIndex", "Language", "Publisher", "Description", "Subjects",
		"Status", "Rating", "Tags", // held in meta.toml, whatever the format
	}

	var all Edits
	filltest.Fill(&all, map[string]any{"Authors.ID": int64(0), "Rating": new(4.5), "Cover": new([]byte{1}), "Fields": &map[string][]string{"volume": {"1"}}})

	v := reflect.ValueOf(all)
	for i := range v.NumField() {
		var e Edits
		reflect.ValueOf(&e).Elem().Field(i).Set(v.Field(i))

		if name := v.Type().Field(i).Name; !slices.Contains(core, name) && len(e.OptionalFields()) == 0 {
			t.Errorf("Edits.%s is neither core nor reported by OptionalFields", name)
		}
	}

	for _, f := range all.OptionalFields() {
		own := f == "volume"
		if v := Validate(Edits{Fields: &map[string][]string{string(f): {"x"}}}, &Book{}); (v == nil) != own {
			t.Errorf("%s set through Edits.Fields: %v", f, v)
		}
	}
}

func TestValidationError(t *testing.T) {
	for _, tc := range []struct {
		ve   ValidationError
		want string
	}{
		{nil, ""},
		{ValidationError{{Field: "x", Message: "y"}}, "x: y"},
		{ValidationError{{Field: "title", Message: "bad"}, {Field: "rating", Message: "worse"}}, "title: bad; rating: worse"},
	} {
		if got := tc.ve.Error(); got != tc.want {
			t.Errorf("Error() = %q, want %q", got, tc.want)
		}
	}
}

func TestPathInfoIsUnobserved(t *testing.T) {
	now := time.Now()
	tests := []struct {
		p    PathInfo
		want bool
	}{
		{PathInfo{}, true},
		{PathInfo{Size: 100, MetaSize: 50}, true},
		{PathInfo{Mtime: now}, false},
		{PathInfo{MetaMtime: now}, false},
	}

	for _, tc := range tests {
		if got := tc.p.IsUnobserved(); got != tc.want {
			t.Errorf("IsUnobserved(%+v) = %v, want %v", tc.p, got, tc.want)
		}
	}
}

func TestPathInfoEqual(t *testing.T) {
	t1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Second)
	a := PathInfo{Size: 100, Mtime: t1, MetaSize: 10, MetaMtime: t2}

	for name, tc := range map[string]struct {
		change func(*PathInfo)
		equal  bool
	}{
		"identical":          {func(*PathInfo) {}, true},
		"same instant, zone": {func(p *PathInfo) { p.Mtime = t1.In(time.FixedZone("EST", -5*3600)) }, true},
		"Size":               {func(p *PathInfo) { p.Size++ }, false},
		"Mtime":              {func(p *PathInfo) { p.Mtime = t2 }, false},
		"MetaSize":           {func(p *PathInfo) { p.MetaSize++ }, false},
		"MetaMtime":          {func(p *PathInfo) { p.MetaMtime = t1 }, false},
	} {
		b := a
		tc.change(&b)

		if a.Equal(b) != tc.equal {
			t.Errorf("%s: Equal = %v", name, !tc.equal)
		}
	}
}

func TestStatusList(t *testing.T) {
	list := StatusList()
	for _, s := range Statuses {
		if !strings.Contains(list, s) {
			t.Errorf("%q missing from StatusList: %q", s, list)
		}
	}
}

func TestJoinAuthors(t *testing.T) {
	tests := []struct {
		name    string
		authors []Author
		sep     string
		want    string
	}{
		{"single", []Author{{Name: "A"}}, " & ", "A"},
		{"two", []Author{{Name: "A"}, {Name: "B"}}, " & ", "A & B"},
		{"skips empty", []Author{{Name: ""}, {Name: "B"}}, " & ", "B"},
		{"all empty → Unknown", []Author{{Name: ""}, {Name: ""}}, " & ", UnknownAuthor},
		{"nil authors", nil, " & ", UnknownAuthor},
		{"custom sep", []Author{{Name: "A"}, {Name: "B"}}, ", ", "A, B"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := JoinAuthors(tc.authors, tc.sep)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateCover(t *testing.T) {
	// Valid cover replacement.
	b := &Book{Bib: Bib{CoverPath: "cover.jpg"}}
	if v := Validate(Edits{Cover: &[]byte{1, 2}}, b); v != nil {
		t.Errorf("valid cover rejected: %v", v)
	}

	// Empty cover.
	if v := Validate(Edits{Cover: &[]byte{}}, b); v == nil {
		t.Fatal("empty cover accepted")
	}

	// No cover path on book.
	noCover := &Book{}
	if v := Validate(Edits{Cover: &[]byte{1}}, noCover); v == nil {
		t.Fatal("cover on book with no existing cover accepted")
	}
}

func TestFirstRepeat(t *testing.T) {
	// No duplicates.
	if got := firstRepeat([]string{"a", "b", "c"}, strings.TrimSpace); got != -1 {
		t.Errorf("no dups = %d", got)
	}
	// Duplicates.
	if got := firstRepeat([]string{"a", "b", "a"}, strings.TrimSpace); got != 2 {
		t.Errorf("dup at = %d", got)
	}
	// Empty.
	if got := firstRepeat([]string{}, strings.TrimSpace); got != -1 {
		t.Errorf("empty = %d", got)
	}
	// Key function transforms.
	if got := firstRepeat([]string{"A", "a"}, strings.ToLower); got != 1 {
		t.Errorf("case-insensitive dup = %d", got)
	}
	// Multiple dups: first occurrence wins.
	if got := firstRepeat([]int{1, 2, 3, 2, 3}, func(x int) int { return x }); got != 3 {
		t.Errorf("first dup = %d", got)
	}
}
