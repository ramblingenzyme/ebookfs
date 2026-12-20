package pdf

import (
	"bytes"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// pdfDoc maps the PDFDocEncoding bytes that differ from Latin-1 (Annex D.3)
// to their code points. U+FFFD stands for the undefined 0x7F, 0x9F and 0xAD.
var pdfDoc = map[byte]rune{
	0x18: '˘', 0x19: 'ˇ', 0x1a: 'ˆ', 0x1b: '˙', 0x1c: '˝', 0x1d: '˛', 0x1e: '˚', 0x1f: '˜',
	0x7f: '\uFFFD',
	0x80: '•', 0x81: '†', 0x82: '‡', 0x83: '…', 0x84: '—', 0x85: '–', 0x86: 'ƒ', 0x87: '⁄',
	0x88: '‹', 0x89: '›', 0x8a: '−', 0x8b: '‰', 0x8c: '„', 0x8d: '“', 0x8e: '”', 0x8f: '‘',
	0x90: '’', 0x91: '‚', 0x92: '™', 0x93: 'ﬁ', 0x94: 'ﬂ', 0x95: 'Ł', 0x96: 'Œ', 0x97: 'Š',
	0x98: 'Ÿ', 0x99: 'Ž', 0x9a: 'ı', 0x9b: 'ł', 0x9c: 'œ', 0x9d: 'š', 0x9e: 'ž', 0x9f: '\uFFFD',
	0xa0: '€', 0xad: '\uFFFD',
}

// text decodes a §7.9.2.2 text string. An ESC-delimited language code after
// a byte order mark is not part of the text.
func text(s pdfString) string {
	b := []byte(s)

	switch {
	case bytes.HasPrefix(b, []byte{0xfe, 0xff}):
		units := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			units = append(units, uint16(b[i])<<8|uint16(b[i+1]))
		}

		return dropLanguage(string(utf16.Decode(units)))
	case bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}):
		return dropLanguage(strings.ToValidUTF8(string(b[3:]), "\uFFFD"))
	}

	var out strings.Builder

	for _, c := range b {
		if r, ok := pdfDoc[c]; ok {
			out.WriteRune(r)
		} else {
			out.WriteRune(rune(c))
		}
	}

	return out.String()
}

func dropLanguage(s string) string {
	for {
		start := strings.IndexByte(s, 0x1b)
		end := strings.IndexByte(s[start+1:], 0x1b)

		if start < 0 || end < 0 {
			return s
		}

		s = s[:start] + s[start+1+end+1:]
	}
}

// encodeText writes ASCII as itself, which PDFDocEncoding shares, and
// anything else as UTF-16BE, which holds every code point.
func encodeText(s string) pdfString {
	ascii := true
	for i := 0; i < len(s); i++ {
		ascii = ascii && s[i] < utf8.RuneSelf
	}

	if ascii {
		return pdfString(s)
	}

	b := []byte{0xfe, 0xff}
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u>>8), byte(u))
	}

	return pdfString(b)
}

// parsePDFDate reads a §7.9.4 date, D:YYYYMMDDHHmmSSOHH'mm, where every
// field after the year is optional and the time is UT without a zone.
func parsePDFDate(s string) (time.Time, bool) {
	s = strings.TrimPrefix(s, "D:")

	fields := []int{0, 1, 1, 0, 0, 0}
	widths := []int{4, 2, 2, 2, 2, 2}

	for i, w := range widths {
		n, ok := digits(s, w)
		if !ok && i == 0 {
			return time.Time{}, false
		}

		if !ok {
			break
		}

		fields[i], s = n, s[w:]
	}

	loc, ok := pdfZone(s)
	if !ok {
		return time.Time{}, false
	}

	return time.Date(fields[0], time.Month(fields[1]), fields[2], fields[3], fields[4], fields[5], 0, loc), true
}

// pdfZone reads the zone suffix: Z, or a sign then HH, then optionally 'mm
// with an optional closing apostrophe. Anything after Z is ignored, since
// Acrobat Distiller writes Z00'00'.
func pdfZone(s string) (*time.Location, bool) {
	if s == "" || s[0] == 'Z' {
		return time.UTC, true
	}

	sign := map[byte]int{'+': 1, '-': -1}[s[0]]
	if sign == 0 {
		return nil, false
	}

	h, ok := digits(s[1:], 2)
	if !ok {
		return nil, false
	}

	m, rest := 0, strings.TrimPrefix(s[3:], "'")
	if rest != "" {
		if m, ok = digits(rest, 2); !ok || strings.TrimPrefix(rest[2:], "'") != "" {
			return nil, false
		}
	}

	return time.FixedZone("", sign*(h*3600+m*60)), true
}

func digits(s string, w int) (int, bool) {
	if len(s) < w || strings.Trim(s[:w], "0123456789") != "" {
		return 0, false
	}

	n := 0
	for _, c := range s[:w] {
		n = n*10 + int(c-'0')
	}

	return n, true
}

func formatPDFDate(t time.Time) string {
	return "D:" + t.Format("20060102150405") + strings.Replace(t.Format("-07:00"), ":", "'", 1)
}

// xmpDateLayouts are the XMP Part 1 §8.2.1.1 forms, each with and without a
// zone. A date without one is read as UTC.
var xmpDateLayouts = []string{
	"2006-01-02T15:04:05.999999999Z07:00", "2006-01-02T15:04Z07:00",
	"2006-01-02T15:04:05.999999999", "2006-01-02T15:04",
	"2006-01-02", "2006-01", "2006",
}

func parseXMPDate(s string) (time.Time, bool) {
	for _, layout := range xmpDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}

	return time.Time{}, false
}
