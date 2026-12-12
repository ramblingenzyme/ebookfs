package opf

import (
	"strings"

	"github.com/ramblingenzyme/ebookfs/internal/identifier"
	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/opf/pkgdoc"
)

// identifiers falls back to an element's XML id as its scheme. Two ids can
// collide, and they then collide like any other duplicate scheme, as ISBN-10
// and ISBN-13 do.
func (o *Package) identifiers() identifier.Set {
	out := identifier.Set{}

	for _, el := range o.d.DCAll("identifier") {
		out.Add(el.Get(), el.ID(), el.OPFAttr("scheme").Get(), identifierType(el))
	}

	return out
}

// identifierType reads the EPUB 3 identifier-type refinement: an ONIX codelist
// 5 code when schemed as one, or a plain name when unschemed. A code from any
// other list is ignored.
func identifierType(el *pkgdoc.Element) string {
	kind := el.Refine("identifier-type")
	if code := kind.Schemed(onixCodelist5).Get(); code != "" {
		if name := onixIdentifierTypes[strings.TrimLeft(code, "0")]; name != "" {
			return name
		}
	}

	return kind.Unschemed().Get()
}

// onixCodelist5 is ONIX's "Product identifier type" list, which D.3.8 gives as
// the example scheme for identifier-type.
const onixCodelist5 = "onix:codelist5"

// onixIdentifierTypes maps codes to scheme keys, with the leading zero
// stripped. Checked against list 5 of ONIX issue 74. It is a subset, so a code
// missing here is unrecognised, not invalid, and the value's URN or the id
// gets a turn. ISBN-10 (02) and ISBN-13 (15) are both isbn.
//
// Three codes are left out on purpose. 01 (proprietary) and 22 (URN) say the
// type is recorded elsewhere. 24 is a co-publisher's ISBN-13, another
// edition's identifier, which would be wrong under isbn.
var onixIdentifierTypes = map[string]string{
	"2":  "isbn",
	"3":  "gtin-13",
	"4":  "upc",
	"5":  "ismn",
	"6":  "doi",
	"13": "lccn",
	"14": "gtin-14",
	"15": "isbn",
	"17": "legal-deposit",
	"25": "ismn",
	"26": "isbn-a",
	"35": "ark",
}
