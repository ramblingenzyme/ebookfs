package cos

import (
	"fmt"
	"strings"
	"testing"
)

func TestScanLiteral(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"simple", "(hello)", "hello"},
		{"nested", "(a(b)c)", "a(b)c"},
		{"escape n", "(a\\nb)", "a\nb"},
		{"escape r", "(a\\rb)", "a\rb"},
		{"escape t", "(a\\tb)", "a\tb"},
		{"escape paren", "(\\(test\\))", "(test)"},
		{"escape backslash", "(a\\\\b)", "a\\b"},
		{"octal", "(\\101)", "A"},
		{"octal 3 digits", "(\\141)", "a"},
		{"octal overflow", "(\\777)", "\xff"}, // 7*64+7*8+7=511, byte wraps to 255
		{"line continuation cr", "(a\\\r\nb)", "ab"},
		{"line continuation lf", "(a\\\nb)", "ab"},
		{"unknown escape", "(a\\zb)", "azb"},
		{"crlf in string", "(a\r\nb)", "a\nb"}, // CR alone or CRLF → LF
		{"cr in string", "(a\rb)", "a\nb"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := NewScanner(strings.NewReader(tc.input), int64(len(tc.input)), 0)
			s.pos++ // skip leading '('

			got, err := s.literal()
			if err != nil {
				t.Fatal(err)
			}

			if string(got) != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestScanIndirect(t *testing.T) {
	input := "1 0 obj\n42\nendobj\n"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	ref, obj, err := s.Indirect()
	if err != nil {
		t.Fatal(err)
	}

	if ref.Num != 1 || ref.Gen != 0 {
		t.Errorf("ref = %v", ref)
	}

	v, _ := Int(obj)
	if v != 42 {
		t.Errorf("obj = %v", obj)
	}
}

func TestScanHexEscapeInName(t *testing.T) {
	// /A#42B → "AB" since #42 = 'B'... no, #42 = 'B' ASCII.
	// Actually #42 = 'B', so /A#42 → A followed by B.
	input := "/A#42 "
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	if obj != Name("AB") {
		t.Errorf("got %q, want AB", obj)
	}
}

func TestScanDeepDict(t *testing.T) {
	// maxDepth+1 levels triggers the guard.
	depth := maxDepth + 1
	input := strings.Repeat("<< /a ", depth) + "1" + strings.Repeat(" >>", depth)
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	_, err := s.Object()
	if err == nil {
		t.Error("should reject nesting at maxDepth")
	}
}

func TestScanDepthGuard(t *testing.T) {
	// At maxDepth (100) brackets, the deepest tooDeep is 99: passes.
	input := strings.Repeat("[", maxDepth) + strings.Repeat("]", maxDepth)
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	_, err := s.Object()
	if err != nil {
		t.Errorf("depth %d rejected: %v", maxDepth, err)
	}

	// One more triggers the guard: deepest tooDeep is 100 >= maxDepth.
	input = strings.Repeat("[", maxDepth+1) + strings.Repeat("]", maxDepth+1)
	s = NewScanner(strings.NewReader(input), int64(len(input)), 0)

	_, err = s.Object()
	if err == nil {
		t.Error("depth maxDepth+1 should be rejected")
	}
}

func TestScanLiteralCRLF(t *testing.T) {
	// §7.3.4.2: CR in a string → LF, and a following LF is consumed.
	input := "(a\r\nb)"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)
	s.pos++ // skip (

	got, err := s.literal()
	if err != nil {
		t.Fatal(err)
	}
	// Should get "a\nb" — CR converted to LF, CRLF → single LF.
	if string(got) != "a\nb" {
		t.Errorf("got %q, want 'a\\nb'", got)
	}
}

func TestScanOctalOneDigit(t *testing.T) {
	// One-digit octal: \7 = 0o7 = bell.
	input := "(\\7a)"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)
	s.pos++

	got, err := s.literal()
	if err != nil {
		t.Fatal(err)
	}

	if got[0] != 7 || got[1] != 'a' {
		t.Errorf("got %v", []byte(got))
	}
}

func TestScanExpectError(t *testing.T) {
	// Expect at EOF → error.
	s := NewScanner(strings.NewReader(""), 0, 0)
	if err := s.Expect("endobj"); err == nil {
		t.Error("expect at EOF should error")
	}
}

func TestScanNegativeRefNumber(t *testing.T) {
	// Negative numbers don't form refs: "-1 0 R" → int(-1) then separate tokens.
	input := "-1 0 R"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	n, ok := Int(obj)
	if !ok || n != -1 {
		t.Errorf("got %v (%T), want -1", obj, obj)
	}
}

func TestScanOctalBoundary(t *testing.T) {
	// Octal \0 → null byte.
	input := "(\\0)"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)
	s.pos++

	got, err := s.literal()
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 1 || got[0] != 0 {
		t.Errorf("got %v", []byte(got))
	}
}

func TestScanRefZeroZero(t *testing.T) {
	// Object 0 gen 0 is technically a ref — PDF spec allows it structurally.
	input := "0 0 R"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	ref, ok := obj.(Ref)
	if !ok || ref.Num != 0 || ref.Gen != 0 {
		t.Errorf("got %v", obj)
	}
}

func TestScanNumberOnlyPlus(t *testing.T) {
	// "+" alone is not a number.
	s := NewScanner(strings.NewReader("+ "), 2, 0)

	_, err := s.Object()
	if err == nil {
		t.Error("bare + should error")
	}
}

func TestScanBufferRefillMidObject(t *testing.T) {
	// A long array that requires the scanner to refill its buffer.
	n := 5000
	elements := make([]string, n)

	for i := range elements {
		elements[i] = fmt.Sprintf("%d", i)
	}

	input := "[" + strings.Join(elements, " ") + "]"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	a, ok := obj.(Array)
	if !ok || len(a) != n {
		t.Errorf("len = %d, want %d", len(a), n)
	}
}

func TestScanIntMax(t *testing.T) {
	input := "9223372036854775807 "
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	n, err := s.Int()
	if err != nil {
		t.Fatal(err)
	}

	if n != 1<<63-1 {
		t.Errorf("n = %d, want %d", n, int64(1<<63-1))
	}
}

func TestScanRefZeroGen(t *testing.T) {
	// Zero generation is valid.
	s := NewScanner(strings.NewReader("42 0 R"), 7, 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	ref, ok := obj.(Ref)
	if !ok {
		t.Fatalf("got %T", obj)
	}

	if ref.Num != 42 || ref.Gen != 0 {
		t.Errorf("ref = %v", ref)
	}
}

func TestScanKeywordWithNull(t *testing.T) {
	// Null byte is a delimiter (below '!').
	input := "null\x00"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	if obj != nil {
		t.Errorf("got %v", obj)
	}
}

func TestScanRefNegativeGen(t *testing.T) {
	// "1 -1 R" — gen is negative. numberOrRef checks gen >= 0.
	// So this should NOT parse as a ref. First call gets "1" as int.
	input := "1 -1 R"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	n, ok := Int(obj)
	if !ok || n != 1 {
		t.Errorf("got %v (%T), want int64(1)", obj, obj)
	}
}

func TestScanLiteralEmpty(t *testing.T) {
	s := NewScanner(strings.NewReader("()"), 2, 0)
	s.pos++

	got, err := s.literal()
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "" {
		t.Errorf("got %q, want empty", got)
	}
}

func TestScanArrayTrailingWhitespace(t *testing.T) {
	input := "[1 2 ]"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	a, ok := obj.(Array)
	if !ok || len(a) != 2 {
		t.Errorf("got %v", obj)
	}
}

func TestScanNumberPlusFloat2(t *testing.T) {
	input := "+3.14 "
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	f, ok := obj.(float64)
	if !ok || f != 3.14 {
		t.Errorf("got %v", obj)
	}
}

func TestScanDictLargeValues(t *testing.T) {
	input := "<</Max 9223372036854775807 /Neg -9223372036854775808>>"
	s := NewScanner(strings.NewReader(input), int64(len(input)), 0)

	obj, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	d := obj.(Dict)
	if n, _ := Int(d["Max"]); n != 1<<63-1 {
		t.Errorf("Max = %d", n)
	}

	if n, _ := Int(d["Neg"]); n != -(1 << 63) {
		t.Errorf("Neg = %d", n)
	}
}
