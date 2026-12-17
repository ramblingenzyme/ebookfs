package cos

import (
	"fmt"
	"reflect"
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
		{"octal one digit", "(\\7a)", "\x07a"},
		{"octal zero", "(\\0)", "\x00"},
		{"empty", "()", ""},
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

func TestScanObject(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		want        Object
	}{
		{"hex escape in a name", "/A#42 ", Name("AB")},
		{"# before one character is kept", "/A#B", Name("A#B")},
		{"# before no hex is kept", "/A#ZZx", Name("A#ZZx")},
		{"negative number is no ref", "-1 0 R", int64(-1)},
		{"object zero", "0 0 R", Ref{Num: 0, Gen: 0}},
		{"generation zero", "42 0 R", Ref{Num: 42, Gen: 0}},
		{"negative generation is no ref", "1 -1 R", int64(1)},
		{"NUL ends a keyword", "null\x00", nil},
		{"space before ]", "[1 2 ]", Array{int64(1), int64(2)}},
		{"plus before a real", "+3.14 ", 3.14},
		{"int64 extremes", "<</Max 9223372036854775807 /Neg -9223372036854775808>>", Dict{"Max": int64(1<<63 - 1), "Neg": int64(-1 << 63)}},
	} {
		s := NewScanner(strings.NewReader(tc.input), int64(len(tc.input)), 0)

		if got, err := s.Object(); err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %#v, %v, want %#v", tc.name, got, err, tc.want)
		}
	}
}

// The reader ends a byte before the declared size, as a truncated file does.
func TestScanObjectAtAShortReadersEnd(t *testing.T) {
	if got, err := NewScanner(strings.NewReader("42 0 R"), 7, 0).Object(); err != nil || got != (Ref{Num: 42}) {
		t.Errorf("%#v, %v", got, err)
	}
}

func TestScanRejects(t *testing.T) {
	for name, input := range map[string]string{
		"bare plus":            "+ ",
		"arrays past maxDepth": strings.Repeat("[", maxDepth+1) + strings.Repeat("]", maxDepth+1),
		"dicts past maxDepth":  strings.Repeat("<< /a ", maxDepth+1) + "1" + strings.Repeat(" >>", maxDepth+1),
	} {
		if _, err := NewScanner(strings.NewReader(input), int64(len(input)), 0).Object(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	atLimit := strings.Repeat("[", maxDepth) + strings.Repeat("]", maxDepth)
	if _, err := NewScanner(strings.NewReader(atLimit), int64(len(atLimit)), 0).Object(); err != nil {
		t.Errorf("arrays at maxDepth: %v", err)
	}

	if err := NewScanner(strings.NewReader(""), 0, 0).Expect("endobj"); err == nil {
		t.Error("Expect at EOF accepted")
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
