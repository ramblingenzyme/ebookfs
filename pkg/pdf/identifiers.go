package pdf

import (
	"encoding/xml"

	"github.com/ramblingenzyme/ebookfs/internal/identifier"
	"github.com/ramblingenzyme/ebookfs/pkg/pdf/internal/xmp"
)

// identifiers collects the packet's identifiers from the places writers put
// them, in this order:
//
//   - xmp:Identifier, whose items each name their scheme in an xmpidq:Scheme
//     qualifier, as calibre writes them;
//   - dc:identifier;
//   - PRISM's doi and isbn, as publishers write them.
func identifiers(p *xmp.Packet) identifier.Set {
	out := identifier.Set{}

	items, _ := p.Items(xmpNS("Identifier"))
	for _, it := range items {
		out.Add(it.Value, "", it.Qualifiers[xml.Name{Space: xmp.NSXMPIdq, Local: "Scheme"}])
	}

	values, _ := p.Values(dc("identifier"))
	for _, v := range values {
		out.Add(v, "")
	}

	for _, scheme := range []string{"doi", "isbn"} {
		for _, ns := range xmp.NSPRISM {
			if v, _ := p.Values(xml.Name{Space: ns, Local: scheme}); len(v) > 0 {
				out.Add(v[0], "", scheme)
			}
		}
	}

	return out
}
