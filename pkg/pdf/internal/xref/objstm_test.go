package xref

import (
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/pdf/internal/cos"
)

func TestObjStmHeader(t *testing.T) {
	tests := []struct {
		name  string
		d     cos.Dict
		size  int64
		wantN int64
		wantF int64
		ok    bool
	}{
		{"valid", cos.Dict{"N": int64(3), "First": int64(12)}, 100, 3, 12, true},
		{"first zero", cos.Dict{"N": int64(0), "First": int64(0)}, 10, 0, 0, true},
		{"first past size", cos.Dict{"N": int64(1), "First": int64(101)}, 100, 0, 0, false},
		{"negative first", cos.Dict{"N": int64(1), "First": int64(-1)}, 100, 0, 0, false},
		{"N too large", cos.Dict{"N": int64(100), "First": int64(12)}, 100, 0, 0, false},
		{"N negative", cos.Dict{"N": int64(-1), "First": int64(12)}, 100, 0, 0, false},
		{"missing N", cos.Dict{"First": int64(12)}, 100, 0, 0, false},
		{"missing First", cos.Dict{"N": int64(3)}, 100, 0, 0, false},
		{"N zero First zero", cos.Dict{"N": int64(0), "First": int64(0)}, 0, 0, 0, true},
		{"first equals size", cos.Dict{"N": int64(0), "First": int64(100)}, 100, 0, 100, true},
		{"N 1 First 0 within first/4+1", cos.Dict{"N": int64(1), "First": int64(0)}, 10, 1, 0, true},
		{"N 2 First 0 exceeds first/4+1", cos.Dict{"N": int64(2), "First": int64(0)}, 10, 0, 0, false},
		{"N 2 First 4 within first/4+1", cos.Dict{"N": int64(2), "First": int64(4)}, 100, 2, 4, true},
		{"N 3 First 4 exceeds first/4+1", cos.Dict{"N": int64(3), "First": int64(4)}, 100, 0, 0, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			n, f, ok := objStmHeader(tc.d, tc.size)
			if ok != tc.ok {
				t.Errorf("ok = %v, want %v", ok, tc.ok)
			}

			if ok {
				if n != tc.wantN {
					t.Errorf("N = %d, want %d", n, tc.wantN)
				}

				if f != tc.wantF {
					t.Errorf("First = %d, want %d", f, tc.wantF)
				}
			}
		})
	}
}

func TestObjStmDecode(t *testing.T) {
	// Build a table with a known object stream.
	// Header: "1 0 2 6" means obj 1 at offset 0, obj 2 at offset 6 from First.
	// Body: "(Hi) (World)" at offsets 0 and 6 from first.
	header := "1 0 2 5"
	body := "(Hi) (World)"
	streamData := header + " " + body
	first := int64(len(header) + 1) // offset to body

	tbl := newTable(nil, 0)
	tbl.objStms[10] = &objStm{
		data:   []byte(streamData),
		header: []int64{1, 0, 2, 5},
		first:  first,
	}

	// Object 1 at index 0: pos = first + 0 = 6 → "(Hi)".
	o, err := tbl.compressed(1, 10, 0)
	if err != nil {
		t.Fatal(err)
	}

	if s, ok := o.(cos.String); !ok || string(s) != "Hi" {
		t.Errorf("obj 1 = %v (%T)", o, o)
	}

	// Object 2 at index 1: pos = first + 5 = 13 → "(World)".
	o2, err := tbl.compressed(2, 10, 1)
	if err != nil {
		t.Fatal(err)
	}

	if s, ok := o2.(cos.String); !ok || string(s) != "World" {
		t.Errorf("obj 2 = %v (%T)", o2, o2)
	}
}

func TestObjStmWrongIndex(t *testing.T) {
	tbl := newTable(nil, 0)
	tbl.objStms[10] = &objStm{
		data:   []byte("stuff"),
		header: []int64{5, 0},
		first:  0,
	}

	// Requesting object 1 when header says object 5.
	_, err := tbl.compressed(1, 10, 0)
	if err == nil {
		t.Error("wrong object number should error")
	}

	// Index out of range.
	_, err = tbl.compressed(5, 10, 1)
	if err == nil {
		t.Error("out of range index should error")
	}

	// Negative index.
	_, err = tbl.compressed(5, 10, -1)
	if err == nil {
		t.Error("negative index should error")
	}
}

func TestObjStmSelfReference(t *testing.T) {
	// Object stream referencing itself should error.
	tbl := newTable(nil, 0)
	tbl.objStms[10] = nil // nil marks "being decoded"

	_, err := tbl.objStm(10)
	if err == nil {
		t.Fatal("expected self-reference error")
	}

	if !strings.Contains(err.Error(), "decode itself") {
		t.Errorf("err = %v", err)
	}
}
