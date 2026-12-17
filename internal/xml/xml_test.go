package xml_test

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/xml"
)

// XML 1.0 §2.2: Char ::= #x9 | #xA | #xD | [#x20-#xD7FF] | [#xE000-#xFFFD] |
// [#x10000-#x10FFFF].
func TestRepresentable(t *testing.T) {
	for _, r := range []rune{0x9, 0xA, 0xD, 0x20, 0xD7FF, 0xE000, 0xFFFD, 0x10000, 0x10FFFF} {
		if s := string(r); !xml.Representable(s) {
			t.Errorf("U+%04X rejected", r)
		}
	}

	for _, r := range []rune{0x0, 0x8, 0xB, 0xC, 0xE, 0x1F, 0xFFFE, 0xFFFF} {
		if s := string(r); xml.Representable(s) {
			t.Errorf("U+%04X accepted", r)
		}
	}

	for _, invalid := range [][]byte{{0xff}, {0xED, 0xA0, 0x80}, {0xED, 0xBF, 0xBF}} {
		if xml.Representable(string(invalid)) {
			t.Errorf("invalid UTF-8 accepted: % x", invalid)
		}
	}

	if !xml.Representable("a\tb\nc\rd") {
		t.Error("ordinary text rejected")
	}
}
