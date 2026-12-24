package cbz

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

// Filing files a comic by series, volume and number, or as an epub is if it
// lacks a series or number (ADR-0041).
func (cbzFormat) Filing(b *book.Bib) formats.Filing {
	if !numbered(b) {
		return formats.FilingByAuthor(b)
	}

	tail := "#" + padNumber(b.Series.Index)

	if v := b.Fields[string(book.FieldVolume)]; len(v) > 0 {
		n, _ := strconv.Atoi(v[0]) // volumePattern has matched it
		tail = fmt.Sprintf("v%02d %s", n, tail)
	}

	return formats.Filing{Group: b.Series.Name, Name: b.Series.Name, Tail: tail}
}

// Identity compares the parts Filing names a comic by, which are already
// normalized: issue "01" is issue "1". No title is blank, so the blank part keeps
// a comic apart from a book identified by title.
func (c cbzFormat) Identity(b *book.Bib) string {
	if !numbered(b) {
		return formats.IdentityByAuthor(b)
	}

	f := c.Filing(b)

	return formats.Identity("", f.Name, f.Tail)
}

func numbered(b *book.Bib) bool { return b.Series != nil && b.Series.Index != "" }

var numberParts = regexp.MustCompile(`^(-?)0*([0-9]+)(.*)$`)

// padNumber pads the whole part to three digits, so "2" sorts before "10". A
// number that does not start with a digit, such as "Annual 1", is left as it
// is.
func padNumber(s string) string {
	m := numberParts.FindStringSubmatch(s)
	if m == nil {
		return s
	}

	return m[1] + strings.Repeat("0", max(3-len(m[2]), 0)) + m[2] + m[3]
}
