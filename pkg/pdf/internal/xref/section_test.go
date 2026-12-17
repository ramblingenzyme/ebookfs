package xref

import (
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/pdf/internal/cos"
)

func TestAdd(t *testing.T) {
	tbl := newTable(nil, 0)

	// First add wins.
	if err := tbl.add(1, entry{kind: 1, a: 100}); err != nil {
		t.Fatal(err)
	}

	if e := tbl.entries[1]; e.a != 100 {
		t.Errorf("first add: a = %d", e.a)
	}

	// Duplicate num: second add does not overwrite.
	if err := tbl.add(1, entry{kind: 1, a: 200}); err != nil {
		t.Fatal(err)
	}

	if e := tbl.entries[1]; e.a != 100 {
		t.Errorf("dup add: a = %d, want 100", e.a)
	}
}

// §7.5.8.2: a zero-width kind field means type 1. §7.5.8.3: a kind past 2
// is free.
func TestAddStreamEntries(t *testing.T) {
	for _, tc := range []struct {
		data []byte
		w    [3]int
		want entry
	}{
		{[]byte{0x00, 0x00, 0x00, 0x42}, [3]int{0, 4, 0}, entry{kind: 1, a: 0x42}},
		{[]byte{0x05, 0x00, 0x01, 0x00}, [3]int{1, 2, 1}, entry{kind: 0, a: 1}},
	} {
		tbl := newTable(nil, 0)
		if err := tbl.addStreamEntries(tc.data, tc.w, []int64{0, 1}); err != nil {
			t.Fatal(err)
		}

		if e := tbl.entries[0]; e.kind != tc.want.kind || e.a != tc.want.a {
			t.Errorf("W %v: entry %+v, want %+v", tc.w, e, tc.want)
		}
	}
}

// A field is at most 8 bytes wide.
func TestWidths(t *testing.T) {
	for _, tc := range []struct {
		in cos.Array
		ok bool
	}{
		{cos.Array{int64(8), int64(8), int64(8)}, true},
		{cos.Array{int64(1), int64(4), int64(2)}, true},
		{cos.Array{int64(8), int64(8), int64(9)}, false},
	} {
		w, err := widths(tc.in)
		if (err == nil) != tc.ok || tc.ok && (w != [3]int{int(tc.in[0].(int64)), int(tc.in[1].(int64)), int(tc.in[2].(int64))}) {
			t.Errorf("widths(%v) = %v, %v", tc.in, w, err)
		}
	}
}

func TestSubsectionsNegative(t *testing.T) {
	d := cos.Dict{"Index": cos.Array{int64(0), int64(-1)}}

	_, err := subsections(d)
	if err == nil {
		t.Error("negative count in Index should error")
	}
}

func TestReadTableEmptySubsection(t *testing.T) {
	input := "xref\n0 0\ntrailer\n<<>>\n"
	r := strings.NewReader(input)
	tbl := newTable(r, int64(len(input)))
	s := cos.NewScanner(r, int64(len(input)), 0)

	_, err := tbl.readTable(s)
	if err != nil {
		t.Fatal(err)
	}

	if len(tbl.entries) != 0 {
		t.Errorf("empty subsection should have no entries, got %d", len(tbl.entries))
	}
}

func TestAddEntriesLimit(t *testing.T) {
	// maxEntries guard: adding more entries than allowed.
	tbl := newTable(nil, 0)
	tbl.added = maxEntries

	err := tbl.add(1, entry{kind: 1, a: 0})
	if err == nil {
		t.Fatal("should error at max entries")
	}

	if !strings.Contains(err.Error(), "more than") {
		t.Errorf("err = %v", err)
	}
}
