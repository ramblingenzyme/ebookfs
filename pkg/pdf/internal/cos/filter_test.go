package cos

import (
	"testing"
)

func TestParam(t *testing.T) {
	d := Dict{"Colors": int64(3), "Columns": int64(0), "Bad": Name("x")}
	if got := param(d, "Colors", 1); got != 3 {
		t.Errorf("Colors = %d, want 3", got)
	}
	// Zero is rejected (v > 0), so it gets the default.
	if got := param(d, "Columns", 1); got != 1 {
		t.Errorf("Columns(0) = %d, want default 1", got)
	}
	// Missing key gets default.
	if got := param(d, "Missing", 5); got != 5 {
		t.Errorf("Missing = %d, want default 5", got)
	}
	// Non-integer gets default.
	if got := param(d, "Bad", 7); got != 7 {
		t.Errorf("Bad = %d, want default 7", got)
	}
	// Values >= 1<<16 get default.
	big := Dict{"X": int64(1 << 16)}
	if got := param(big, "X", 2); got != 2 {
		t.Errorf("too large = %d, want default 2", got)
	}
}

func TestInflateRejectsTruncated(t *testing.T) {
	// Valid zlib header but truncated body.
	_, err := inflate([]byte{0x78, 0x9c})
	if err == nil {
		t.Error("truncated zlib should error")
	}
}

func TestFilterSkipsNonName(t *testing.T) {
	// Decode with a filter entry that isn't a Name: should skip it.
	d := Dict{"Filter": Array{int64(42), Name("ASCIIHexDecode")}}
	data := []byte("4142>")

	got, err := Decode(d, data)
	if err != nil {
		t.Fatal(err)
	}
	// Non-name filters are skipped, so ASCIIHexDecode should still process.
	if string(got) != "AB" {
		t.Errorf("got %q, want AB", got)
	}
}

func TestUnpredictPNGInvalidFilter(t *testing.T) {
	// Filter kind 5 is invalid.
	_, err := unpredictPNG([]byte{5, 0, 0}, 1, 2)
	if err == nil {
		t.Error("invalid PNG filter should error")
	}
}
