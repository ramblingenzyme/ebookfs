package book

import (
	"strings"
	"testing"
	"time"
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

func TestValidationError(t *testing.T) {
	ve := ValidationError{
		{Field: "title", Message: "bad"},
		{Field: "rating", Message: "worse"},
	}
	got := ve.Error()

	if got != "title: bad; rating: worse" {
		t.Errorf("Error() = %q", got)
	}

	if (ValidationError{}).Error() != "" {
		t.Error("empty ValidationError.Error() not empty")
	}

	if (ValidationError{{Field: "x", Message: "y"}}).Error() != "x: y" {
		t.Error("single-field ValidationError format wrong")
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
	b := a // copy

	if !a.Equal(b) {
		t.Error("identical should be equal")
	}

	// Size difference.
	b.Size = 101
	if a.Equal(b) {
		t.Error("size diff should not be equal")
	}

	// Mtime difference.
	b = a
	b.Mtime = t2

	if a.Equal(b) {
		t.Error("mtime diff should not be equal")
	}

	// MetaSize.
	b = a
	b.MetaSize = 11

	if a.Equal(b) {
		t.Error("metasize diff should not be equal")
	}

	// MetaMtime.
	b = a
	b.MetaMtime = t1

	if a.Equal(b) {
		t.Error("MetaMtime diff should not be equal")
	}

	// Equal via different clocks: same instant, different location.
	b = a
	b.Mtime = t1.In(time.FixedZone("EST", -5*3600))

	if !a.Equal(b) {
		t.Error("same instant different zone should be equal (Equal uses Time.Equal)")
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
