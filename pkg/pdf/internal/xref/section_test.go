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

func TestAddStreamEntriesZeroWidthKind(t *testing.T) {
	// W[0 4 0]: zero-width kind field means type 1 (§7.5.8.2).
	tbl := newTable(nil, 0)
	data := []byte{0x00, 0x00, 0x00, 0x42}
	w := [3]int{0, 4, 0}
	index := []int64{0, 1}

	err := tbl.addStreamEntries(data, w, index)
	if err != nil {
		t.Fatal(err)
	}

	if e := tbl.entries[0]; e.kind != 1 || e.a != 0x42 {
		t.Errorf("entry[0] = %+v, want kind=1 offset=66", e)
	}
}

func TestAddStreamEntriesKindOver2(t *testing.T) {
	// §7.5.8.3: any kind > 2 is treated as free (kind 0).
	tbl := newTable(nil, 0)
	data := []byte{0x05, 0x00, 0x01, 0x00}
	w := [3]int{1, 2, 1}
	index := []int64{0, 1}

	if err := tbl.addStreamEntries(data, w, index); err != nil {
		t.Fatal(err)
	}

	if e := tbl.entries[0]; e.kind != 0 {
		t.Errorf("kind = %d, want 0", e.kind)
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

func TestWidthsBoundary(t *testing.T) {
	// Width of exactly 8 should pass.
	w, err := widths(cos.Array{int64(8), int64(8), int64(8)})
	if err != nil {
		t.Fatal(err)
	}

	if w != [3]int{8, 8, 8} {
		t.Errorf("w = %v", w)
	}

	// Width of 9 should fail.
	_, err = widths(cos.Array{int64(8), int64(8), int64(9)})
	if err == nil {
		t.Error("width 9 should fail")
	}

	// Exactly 3 elements is fine.
	w3, err := widths(cos.Array{int64(1), int64(4), int64(2)})
	if err != nil || w3 != [3]int{1, 4, 2} {
		t.Errorf("basic: w=%v err=%v", w3, err)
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
