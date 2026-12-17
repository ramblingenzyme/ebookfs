package cos_test

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"encoding/hex"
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
		{"ASCIIHex odd after whitespace", cos.Dict{"Filter": cos.Name("ASCIIHexDecode")}, []byte("4465 666>"), []byte("Def`")},
		{"ASCIIHex stops at >", cos.Dict{"Filter": cos.Name("ASCIIHexDecode")}, []byte("4142>4344"), []byte("AB")},
		{"a filter that is no name is skipped", cos.Dict{"Filter": cos.Array{int64(42), cos.Name("ASCIIHexDecode")}}, []byte("4142>"), []byte("AB")},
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
	png := cos.Dict{"Filter": cos.Name("FlateDecode"), "DecodeParms": cos.Dict{"Predictor": int64(12)}}

	for name, tc := range map[string]struct {
		dict cos.Dict
		data []byte
	}{
		"unknown filter":  {cos.Dict{"Filter": cos.Name("DCTDecode")}, []byte("zz>")},
		"bad hex digit":   {cos.Dict{"Filter": cos.Name("ASCIIHexDecode")}, []byte("zz>")},
		"truncated Flate": {cos.Dict{"Filter": cos.Name("FlateDecode")}, []byte{0x78, 0x9c}},
		"PNG row type 5":  {png, deflate([]byte{5, 0})},
		"PNG row type 9":  {png, deflate([]byte{9, 0})},
	} {
		if _, err := cos.Decode(tc.dict, tc.data); err == nil {
			t.Errorf("%s: Decode succeeded", name)
		}
	}
}

// §7.9.2.2: UTF-16BE or UTF-8 after a byte order mark, otherwise
// PDFDocEncoding, which differs from Latin-1 at 0x84 and 0x92. A UTF-16 string
// may carry a language escape, ESC code ESC, which Text drops.
func TestText(t *testing.T) {
	for _, s := range []string{"Hello", "Édition", "日本語", "𝕌x"} {
		if got := cos.Text(cos.TextString(s)); got != s {
			t.Errorf("Text(TextString(%q)) = %q", s, got)
		}
	}

	for raw, want := range map[string]string{
		"\xEF\xBB\xBFhi": "hi",
		"\xFE\xFF\x00\x1B\x00e\x00n\x00\x1B\x00f\x00r": "fr",
		"\x92": "™",
		"\x84": "—",
	} {
		if got := cos.Text(cos.String(raw)); got != want {
			t.Errorf("Text(%q) = %q, want %q", raw, got, want)
		}
	}
}
