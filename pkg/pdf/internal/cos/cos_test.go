package cos_test

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/pdf/internal/cos"
)

func deflate(b []byte) []byte {
	var buf bytes.Buffer

	zw := zlib.NewWriter(&buf)
	_, _ = zw.Write(b)
	_ = zw.Close()

	return buf.Bytes()
}

// The vectors are worked by hand from §7.4.4.4 and the PNG specification, one
// row per PNG filter type, so each row's arithmetic can be checked on paper.
func TestDecode(t *testing.T) {
	a85 := make([]byte, ascii85.MaxEncodedLen(5))
	a85 = a85[:ascii85.Encode(a85, []byte("hello"))]

	png := []byte{
		1, 1, 1, 1, // Sub:     1 2 3
		2, 1, 1, 1, // Up:      2 3 4
		3, 1, 0, 0, // Average: 2 2 3
		4, 0, 0, 0, // Paeth:   2 2 3
	}

	for _, tc := range []struct {
		name string
		dict cos.Dict
		data []byte
		want []byte
	}{
		{"no filter", cos.Dict{}, []byte("raw"), []byte("raw")},
		{"ASCIIHex", cos.Dict{"Filter": cos.Name("ASCIIHexDecode")}, []byte("68 65\n6C6c6F>junk"), []byte("hello")},
		{"ASCIIHex odd", cos.Dict{"Filter": cos.Name("AHx")}, []byte("414>"), []byte("A@")},
		{"ASCII85", cos.Dict{"Filter": cos.Name("ASCII85Decode")}, append(append([]byte("<~"), a85...), "~>junk"...), []byte("hello")},
		{"Flate", cos.Dict{"Filter": cos.Name("FlateDecode")}, deflate([]byte("hello")), []byte("hello")},
		{"chain", cos.Dict{"Filter": cos.Array{cos.Name("AHx"), cos.Name("Fl")}}, []byte(hex.EncodeToString(deflate([]byte("hello"))) + ">"), []byte("hello")},
		{
			"PNG predictors",
			cos.Dict{"Filter": cos.Name("FlateDecode"), "DecodeParms": cos.Dict{"Predictor": int64(12), "Columns": int64(3)}},
			deflate(png),
			[]byte{1, 2, 3, 2, 3, 4, 2, 2, 3, 2, 2, 3},
		},
		{
			"PNG row longer than the data",
			cos.Dict{"Filter": cos.Name("FlateDecode"), "DecodeParms": cos.Dict{
				"Predictor": int64(12), "Colors": int64(65535), "BitsPerComponent": int64(65535), "Columns": int64(65535),
			}},
			deflate([]byte{0, 1, 2}),
			[]byte{1, 2},
		},
		{
			"TIFF predictor",
			cos.Dict{"Filter": cos.Name("FlateDecode"), "DecodeParms": cos.Dict{"Predictor": int64(2), "Columns": int64(3)}},
			deflate([]byte{1, 1, 1, 5, 1, 1}),
			[]byte{1, 2, 3, 5, 6, 7},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cos.Decode(tc.dict, tc.data)
			if err != nil || !bytes.Equal(got, tc.want) {
				t.Errorf("Decode = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestDecodeRejectsWhatItCannotRead(t *testing.T) {
	for name, d := range map[string]cos.Dict{
		"unknown filter":   {"Filter": cos.Name("DCTDecode")},
		"bad hex digit":    {"Filter": cos.Name("ASCIIHexDecode")},
		"bad PNG row type": {"Filter": cos.Name("FlateDecode"), "DecodeParms": cos.Dict{"Predictor": int64(12)}},
	} {
		t.Run(name, func(t *testing.T) {
			data := []byte("zz>")
			if name == "bad PNG row type" {
				data = deflate([]byte{9, 0})
			}

			if _, err := cos.Decode(d, data); err == nil {
				t.Error("Decode succeeded")
			}
		})
	}
}

func TestUTF16TextRoundTrip(t *testing.T) {
	for _, s := range []string{"Hello", "Édition", "日本語", "𝕌x"} {
		enc := cos.TextString(s)
		got := cos.Text(enc)

		if got != s {
			t.Errorf("Text(TextString(%q)) = %q", s, got)
		}
	}
}

func TestUTF8BOMStripped(t *testing.T) {
	s := cos.String{0xEF, 0xBB, 0xBF, 'h', 'i'}
	if got := cos.Text(s); got != "hi" {
		t.Errorf("UTF-8 BOM: %q", got)
	}
}

func TestLanguageEscapeStripped(t *testing.T) {
	// In UTF-16BE: ESC = 0x001B. Pattern is ESC xxx ESC (regex \x1B[^\x1B]*\x1B).
	// Build: BOM + ESC(001B) + "en"(0065 006E) + ESC(001B) + "fr"(0066 0072)
	raw := cos.String{0xFE, 0xFF, 0x00, 0x1B, 0x00, 0x65, 0x00, 0x6E, 0x00, 0x1B, 0x00, 0x66, 0x00, 0x72}
	got := cos.Text(raw)

	if got != "fr" {
		t.Errorf("language escape: %q", got)
	}
}

func TestPDFDocSpecialChars(t *testing.T) {
	// 0x92 = U+2122 (™) in PDFDoc, differs from Latin-1.
	if got := cos.Text(cos.String{0x92}); got != "™" {
		t.Errorf("PDFDoc 0x92: %q", got)
	}
	// 0x84 = U+2014 (—).
	if got := cos.Text(cos.String{0x84}); got != "—" {
		t.Errorf("PDFDoc 0x84: %q", got)
	}
}

func TestHexFilterOddDigit(t *testing.T) {
	// "4465 666>" → strip ">" and whitespace → "4465666" → odd → "44656660" → "Def`"
	out, err := cos.Decode(cos.Dict{"Filter": cos.Name("ASCIIHexDecode")}, []byte("4465 666>"))
	if err != nil {
		t.Fatal(err)
	}

	if string(out) != "Def`" {
		t.Errorf("odd digit: %q", out)
	}
}

func TestAppendNameEscapes(t *testing.T) {
	// cos.Append on a Name with special chars must use #XX encoding.
	var b []byte

	b = cos.Append(b, cos.Name("A#B C"))
	// '#' and ' ' are encoded.
	s := string(b)
	if !strings.Contains(s, "#23") {
		t.Errorf("hash not escaped in name: %s", s)
	}

	if !strings.Contains(s, "#20") {
		t.Errorf("space not escaped in name: %s", s)
	}
}

func TestHexFilterTruncation(t *testing.T) {
	// Hex data with > in the middle: only content before > is decoded.
	out, err := cos.Decode(cos.Dict{"Filter": cos.Name("ASCIIHexDecode")}, []byte("4142>4344"))
	if err != nil {
		t.Fatal(err)
	}

	if string(out) != "AB" {
		t.Errorf("hex truncation: %q", out)
	}
}

func TestNameHexEscapePartial(t *testing.T) {
	// A # with only one hex digit after: raw scan keeps it literally.
	// /B#2C — but there are only two digits (2C). Check that a single-digit
	// trailing # is preserved (no out-of-bounds).
	data := []byte("/A#B")
	// Scanner: reads name until delimiter. "#" followed by "B" (one char, end
	// of data) → i+2 < len fails → '#' kept literal.
	s := cos.NewScanner(bytes.NewReader(data), int64(len(data)), 0)

	o, err := s.Object()
	if err != nil {
		t.Fatal(err)
	}

	if string(o.(cos.Name)) != "A#B" {
		t.Errorf("partial # escape: %q", o.(cos.Name))
	}
}

func TestNameHexEscapeInvalidHex(t *testing.T) {
	// "#ZZ" — not valid hex; the '#' is kept literally.
	data := []byte("/A#ZZx")
	s := cos.NewScanner(bytes.NewReader(data), int64(len(data)), 0)
	o, _ := s.Object()

	if string(o.(cos.Name)) != "A#ZZx" {
		t.Errorf("invalid hex name: %q", o.(cos.Name))
	}
}
