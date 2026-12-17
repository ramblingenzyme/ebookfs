package cos

import (
	"strings"
	"testing"
)

func TestInt(t *testing.T) {
	// int64 passes through.
	if v, ok := Int(int64(42)); !ok || v != 42 {
		t.Errorf("int64 = %d, %v", v, ok)
	}
	// Float64 with no fractional part converts.
	if v, ok := Int(float64(42.0)); !ok || v != 42 {
		t.Errorf("float64 whole = %d, %v", v, ok)
	}
	// Float64 with fraction rejects.
	if _, ok := Int(float64(42.5)); ok {
		t.Error("float64 fractional should not convert")
	}
	// Other types reject.
	if _, ok := Int(Name("x")); ok {
		t.Error("Name should not convert")
	}

	if _, ok := Int(nil); ok {
		t.Error("nil should not convert")
	}
}

func TestAppendScalars(t *testing.T) {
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

func TestAppendName(t *testing.T) {
	tests := []struct {
		input Name
		want  string
	}{
		{"Type", "/Type"},
		{"simple", "/simple"},
		{Name("has space"), "/has#20space"},
		{Name("has#hash"), "/has#23hash"},
		{Name("has(paren"), "/has#28paren"},
		{Name(""), "/"},
		{Name("a\x00b"), "/a#00b"},
	}
	for _, tc := range tests {
		t.Run(string(tc.input), func(t *testing.T) {
			got := string(Append(nil, tc.input))
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAppendArray(t *testing.T) {
	got := string(Append(nil, Array{int64(1), Name("x")}))
	if got != "[1 /x]" {
		t.Errorf("got %q", got)
	}
	// Empty array.
	if got := string(Append(nil, Array{})); got != "[]" {
		t.Errorf("empty = %q", got)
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
