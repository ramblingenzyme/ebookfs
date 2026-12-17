package cos

import (
	"strings"
	"testing"
)

func TestInt(t *testing.T) {
	for _, tc := range []struct {
		in   Object
		want int64
		ok   bool
	}{
		{int64(42), 42, true},
		{float64(42), 42, true},
		{42.5, 0, false},
		{Name("x"), 0, false},
		{nil, 0, false},
	} {
		if got, ok := Int(tc.in); got != tc.want || ok != tc.ok {
			t.Errorf("Int(%#v) = %d, %v", tc.in, got, ok)
		}
	}
}

func TestAppend(t *testing.T) {
	tests := []struct {
		name  string
		input Object
		want  string
	}{
		{"null", nil, "null"},
		{"true", true, "true"},
		{"false", false, "false"},
		{"int64", int64(42), "42"},
		{"negative int", int64(-7), "-7"},
		{"float", float64(3.14), "3.14"},
		{"float whole", float64(5.0), "5"},
		{"name", Name("Type"), "/Type"},
		{"empty name", Name(""), "/"},
		{"name with a space", Name("has space"), "/has#20space"},
		{"name with a hash", Name("has#hash"), "/has#23hash"},
		{"name with a paren", Name("has(paren"), "/has#28paren"},
		{"name with NUL", Name("a\x00b"), "/a#00b"},
		{"array", Array{int64(1), Name("x")}, "[1 /x]"},
		{"empty array", Array{}, "[]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := string(Append(nil, tc.input))
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAppendStream(t *testing.T) {
	s := &Stream{
		Dict:   Dict{"Type": Name("XObject")},
		Data:   []byte("hello"),
		Offset: 100,
	}
	got := string(Append(nil, s))

	if !strings.Contains(got, "/Length 5") {
		t.Errorf("missing Length: %q", got)
	}

	if !strings.Contains(got, "stream\nhello\nendstream") {
		t.Errorf("missing stream content: %q", got)
	}
}
