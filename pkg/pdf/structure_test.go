package pdf_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

// §7.5.5: startxref gives the byte offset of the last cross-reference
// section, so an offset equal to the file size points past the last byte.
// Both files are 28 bytes long.
func TestStartxrefAtFileSize(t *testing.T) {
	for _, tc := range []struct{ offset, want string }{{"28", "outside the file"}, {"27", ""}} {
		_, err := pdf.Open(write(t, []byte("%PDF-1.7\nstartxref\n"+tc.offset+"\n%%EOF\n")))
		if !errors.Is(err, pdf.ErrNotPDF) || strings.Contains(err.Error(), "outside the file") != (tc.want != "") {
			t.Errorf("startxref %s: err = %v", tc.offset, err)
		}
	}
}

// The README's tolerances: null bytes after %%EOF.
func TestTrailingNullBytes(t *testing.T) {
	data := append(doc{objs: objects("", "/Title (T)", nil), trailer: "/Info 2 0 R"}.bytes(), make([]byte, 1024)...)
	if got := open(t, write(t, data)).Title; got != "T" {
		t.Errorf("Title = %q", got)
	}
}

// §7.3.10: a reference of the wrong generation resolves to null, so the file
// has no information dictionary.
func TestWrongGenerationIsNull(t *testing.T) {
	b := open(t, write(t, doc{objs: objects("", "/Title (T)", nil), trailer: "/Info 2 1 R"}.bytes()))
	if b.Title != "" {
		t.Errorf("Title = %q", b.Title)
	}
}

// §7.5.8.4: a hybrid file's table ranks above the stream its XRefStm names.
// Each points object 2 at a different version of the dictionary.
func TestHybridTableRanksAboveStream(t *testing.T) {
	var b bytes.Buffer

	b.WriteString("%PDF-1.7\n")

	var offs []int

	for _, body := range []string{
		"1 0 obj\n<</Type/Catalog/Pages 3 0 R>>\nendobj\n",
		"2 0 obj\n<</Title (Table)>>\nendobj\n",
		"2 0 obj\n<</Title (Stream)>>\nendobj\n",
		"3 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n",
	} {
		offs = append(offs, b.Len())
		b.WriteString(body)
	}

	stm := b.Len()
	row := binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint32([]byte{1}, uint32(offs[2])), 0)
	fmt.Fprintf(&b, "4 0 obj\n%s\nendobj\n", streamObj("/Type/XRef/Size 5/W[1 4 2]/Index[2 1]", row))

	table := b.Len()
	fmt.Fprintf(&b, "xref\n0 5\n0000000000 65535 f \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n",
		offs[0], offs[1], offs[3], stm)
	fmt.Fprintf(&b, "trailer\n<</Size 5/Root 1 0 R/Info 2 0 R/XRefStm %d>>\nstartxref\n%d\n%%%%EOF\n", stm, table)

	if got := open(t, write(t, b.Bytes())).Title; got != "Table" {
		t.Errorf("Title = %q, want the table's", got)
	}
}
