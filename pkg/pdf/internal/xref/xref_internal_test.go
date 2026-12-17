package xref

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/pdf/internal/cos"
)

func TestFindStartxref(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		size    int64
		wantOff int
		wantErr bool
	}{
		{"valid", "%PDF-1.7\nxref\n0 1\n0000000000 65535 f \ntrailer\n<<>>\nstartxref\n9\n%%EOF\n", 0, 9, false},
		{"no startxref", "%PDF-1.7\nno startxref here\n", 0, 0, true},
		{"negative", "%PDF-1.7\nstartxref\n-1\n%%EOF\n", 0, 0, true},
		{"past end", "%PDF-1.7\nstartxref\n9999\n%%EOF\n", 0, 0, true},
		{"boundary size-1", "%PDF-1.7\nstartxref\n8\n%%EOF\n", 0, 8, false},
		{"offset equals size", "%PDF-1.7\nstartxref\n17\n%%EOF\n", 17, 0, true},
		{"empty file", "", 0, 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sz := tc.size
			if sz == 0 {
				sz = int64(len(tc.data))
			}

			tbl := newTable(strings.NewReader(tc.data), sz)
			off, err := tbl.findStartxref()

			if tc.wantErr {
				if err == nil {
					t.Errorf("off = %d, want error", off)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if off != int64(tc.wantOff) {
				t.Errorf("off = %d, want %d", off, tc.wantOff)
			}
		})
	}
}

func TestNewRef(t *testing.T) {
	t1 := newTable(nil, 0)
	r1 := t1.newRef()

	if r1.Num != 0 {
		t.Errorf("first ref num = %d", r1.Num)
	}

	r2 := t1.newRef()
	if r2.Num != 1 {
		t.Errorf("second ref num = %d", r2.Num)
	}

	if r2.Gen != 0 {
		t.Errorf("gen = %d", r2.Gen)
	}
}

func TestScanToEndstream(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    string
		wantErr bool
	}{
		{"trailing text", "hello world\nendstream\nrest", "hello world", false},
		{"no endstream", "no terminator here", "", true},
		{"empty stream", "endstream", "", false},
		{"trailing crlf trimmed", "abc\r\nendstream", "abc", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tbl := newTable(strings.NewReader(tc.data), int64(len(tc.data)))
			got, err := tbl.scanToEndstream(0)

			if tc.wantErr {
				if err == nil {
					t.Errorf("got %q, want error", got)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if string(got) != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFindStartxrefBoundary(t *testing.T) {
	// startxref offset exactly equals file size → out of bounds.
	body := "%PDF-1.7\nhello\nstartxref\n15\n%%EOF\n"
	// len(body) is 33; 15 is inside; file_size - 1 = 32.
	// Let's make startxref point to exactly size:
	size := int64(len(body))
	data := fmt.Sprintf("%%PDF-1.7\nhello\nstartxref\n%d\n%%%%EOF\n", size)

	_, err := Open(strings.NewReader(data), int64(len(data)))
	if err == nil {
		t.Fatal("startxref == size should be out of bounds")
	}

	if !strings.Contains(err.Error(), "outside") {
		t.Errorf("err = %v", err)
	}
}

func TestResolveMissingRef(t *testing.T) {
	// Ref to non-existent object number resolves to null.
	tbl := newTable(nil, 0)

	obj, err := tbl.Resolve(cos.Ref{Num: 999})
	if err != nil {
		t.Fatal(err)
	}

	if obj != nil {
		t.Errorf("missing ref resolved to %v, want nil", obj)
	}
}

func TestResolveGenerationMismatch(t *testing.T) {
	tbl := newTable(nil, 0)
	// kind=1 with gen=2, but requesting gen=5.
	tbl.entries[1] = entry{kind: 1, a: 0, b: 2}

	obj, err := tbl.Resolve(cos.Ref{Num: 1, Gen: 5})
	if err != nil {
		t.Fatal(err)
	}

	if obj != nil {
		t.Errorf("gen mismatch should resolve to nil, got %v", obj)
	}
}

func TestOpenWithTrailingNulls(t *testing.T) {
	// Some writers pad with null bytes after %%EOF.
	pdf := "%PDF-1.7\nxref\n0 1\n0000000000 65535 f \ntrailer\n<</Root 1 0 R>>\nstartxref\n9\n%%EOF\n" + strings.Repeat("\x00", 50)
	r := strings.NewReader(pdf)

	tbl, err := Open(r, int64(len(pdf)))
	if err != nil {
		t.Fatal(err)
	}

	if tbl.entries[0].kind != 0 {
		t.Errorf("entry[0].kind = %d", tbl.entries[0].kind)
	}
}

func TestOpenStreamObjstm(t *testing.T) {
	// Build a valid PDF where objects 1 and 2 are inside an object stream.
	// This exercises the compressed() → objStm() path through Open().
	header := "%PDF-1.7\n"
	// Object 1: the object stream (uncompressed).
	// Contains objects 2 and 3 as dict values.
	objstmObjOff := len(header)
	// Stream data: "2 0 3 5 <</Type/Catalog>><</Title/Hi>>"
	// Objects: 2 at offset 0 from First, 3 at offset 5 from First.
	objstmBody := "2 0 3 5 <</Type/Catalog>><</Title/Hi>>"
	objstmFirst := 8 // offset of body in stream data
	objstm := fmt.Sprintf("1 0 obj\n<</Type/ObjStm/N 2/First %d>>\nstream\n%s\nendstream\nendobj\n", objstmFirst, objstmBody)
	// Xref stream (obj 4). W=[1 4 2] means kind(1) + field1(4) + field2(2).
	xrefObjOff := len(header) + len(objstm)
	// Entries: obj0 free, obj1 uncompressed at objstmObjOff, obj2 kind=2 stm=1 idx=0, obj3 kind=2 stm=1 idx=1, obj4 uncompressed at xrefObjOff.
	// W[1 4 2]: each entry is 1+4+2=7 bytes.
	xrefData := []byte{
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // obj 0: kind=0 (free)
		0x01, byte(objstmObjOff >> 24), byte(objstmObjOff >> 16), byte(objstmObjOff >> 8), byte(objstmObjOff), 0x00, 0x00, // obj 1: kind=1, offset=objstmObjOff, gen=0
		0x02, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, // obj 2: kind=2, stm=1, idx=0
		0x02, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, // obj 3: kind=2, stm=1, idx=1
		0x01, byte(xrefObjOff >> 24), byte(xrefObjOff >> 16), byte(xrefObjOff >> 8), byte(xrefObjOff), 0x00, 0x00, // obj 4: kind=1
	}
	xrefStream := "4 0 obj\n<</Type/XRef/W[1 4 2]/Size 5/Root 2 0 R>>\nstream\n" + string(xrefData) + "\nendstream\nendobj\n"
	pdf := header + objstm + xrefStream + fmt.Sprintf("startxref\n%d\n%%%%EOF\n", xrefObjOff)

	r := bytes.NewReader([]byte(pdf))

	tbl, err := Open(r, int64(len(pdf)))
	if err != nil {
		t.Fatal(err)
	}

	// Resolve object 2 (inside the objstm).
	o, err := tbl.Resolve(cos.Ref{Num: 2})
	if err != nil {
		t.Fatal(err)
	}

	d, ok := o.(cos.Dict)
	if !ok {
		t.Fatalf("obj 2 = %T", o)
	}

	if d["Type"] != cos.Name("Catalog") {
		t.Errorf("Type = %v", d["Type"])
	}
}
