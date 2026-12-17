package pdf_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

// xrefStreamFile is a PDF whose object 6 is the raw body objStm, at offset 9,
// and whose only cross-reference section is a stream of entries.
func xrefStreamFile(t *testing.T, objStm, dict string, entries []byte) string {
	t.Helper()

	head := "%PDF-1.7\n6 0 obj\n" + objStm + "\nendobj\n"
	data := fmt.Appendf(nil, "%s9 0 obj\n<</Type /XRef /Root 1 0 R /Size 10 %s /Length %d>>\nstream\n%s\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n",
		head, dict, len(entries), entries, len(head))

	path := filepath.Join(t.TempDir(), "hostile.pdf")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	return path
}

// Each file would exhaust memory or the stack, which no caller can recover
// from, or panic.
func TestOpenSurvivesAHostileCrossReferenceStream(t *testing.T) {
	const objStm = "<</Type /ObjStm /N 1 /First 4 /Length %s>>\nstream\n1 0 <<>>\nendstream"

	for _, tc := range []struct {
		name, length, dict string
		entries            []byte
	}{
		{"entries of no width", "8", "/W [0 0 0] /Index [0 9000000000000000000]", nil},
		{"index that overflows when doubled", "8", "/W [1 1 8] /Index [1 1 6 1]", []byte{2, 6, 0x40, 0, 0, 0, 0, 0, 0, 0, 1, 9, 0, 0, 0, 0, 0, 0, 0, 0}},
		{"object stream holding its own Length", "1 0 R", "/W [1 1 1] /Index [1 1 6 1]", []byte{2, 6, 0, 1, 9, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := xrefStreamFile(t, fmt.Sprintf(objStm, tc.length), tc.dict, tc.entries)
			if _, err := pdf.Open(path); !errors.Is(err, pdf.ErrNotPDF) {
				t.Errorf("Open err = %v, want ErrNotPDF", err)
			}
		})
	}
}

// A million "[" must fail cleanly, not exhaust the stack.
func TestOpenSurvivesHostileNesting(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title "+strings.Repeat("[", 1<<20), nil), trailer: "/Info 2 0 R"}.bytes())

	if _, err := pdf.Open(p); !errors.Is(err, pdf.ErrNotPDF) {
		t.Errorf("Open err = %v, want ErrNotPDF", err)
	}
}

// A packet over the tag cap, or one that is not XML, is ignored, so the
// dictionary's title stands.
func TestOpenIgnoresAnUnreadablePacket(t *testing.T) {
	for name, props := range map[string]string{
		"over the tag cap": strings.Repeat("<a/>", 1<<19),
		"not XML":          "<a>",
	} {
		t.Run(name, func(t *testing.T) {
			xmp := packet("<dc:title>Packet</dc:title>" + props)
			p := write(t, doc{objs: objects("", "/Title (Title)", xmp), trailer: "/Info 2 0 R"}.bytes())

			if got := open(t, p).Title; got != "Title" {
				t.Errorf("Title = %q, want the dictionary's", got)
			}
		})
	}
}
