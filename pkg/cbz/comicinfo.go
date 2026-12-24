package cbz

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
	"github.com/ramblingenzyme/ebookfs/internal/zipfile"
)

const emptyComicInfo = `<?xml version="1.0" encoding="utf-8"?>
<ComicInfo>
</ComicInfo>
`

// comicInfo is a parsed ComicInfo.xml. Its element names match in any case,
// since some taggers write <writer> for the schema's <Writer>.
type comicInfo struct{ doc *etree.Document }

// schemaOrder is the order of ComicInfo's children, an xs:sequence, in the
// v2.1 draft schema. It is v2.0's order with four elements added.
var schemaOrder = []string{
	"Title", "Series", "Number", "Count", "Volume", "AlternateSeries",
	"AlternateNumber", "AlternateCount", "Summary", "Notes", "Year", "Month",
	"Day", "Writer", "Penciller", "Inker", "Colorist", "Letterer",
	"CoverArtist", "Editor", "Translator", "Publisher", "Imprint", "Genre",
	"Tags", "Web", "PageCount", "LanguageISO", "Format", "BlackAndWhite",
	"Manga", "Characters", "Teams", "Locations", "ScanInformation", "StoryArc",
	"StoryArcNumber", "SeriesGroup", "AgeRating", "Pages", "CommunityRating",
	"MainCharacterOrTeam", "Review", "GTIN",
}

// parseComicInfo returns an empty document if the archive has no ComicInfo.xml.
func (f *File) parseComicInfo() (*comicInfo, error) {
	name := f.info
	if name == "" {
		doc, err := xmltree.Parse([]byte(emptyComicInfo))
		return &comicInfo{doc: doc}, err
	}

	data, err := zipfile.Read(f.zip, name, maxComicInfoSize)
	if err != nil {
		return nil, err
	}

	doc, err := xmltree.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	if root := doc.Root(); !strings.EqualFold(root.Tag, "ComicInfo") {
		return nil, fmt.Errorf("%s: root element is <%s>, not <ComicInfo>", name, root.Tag)
	}

	return &comicInfo{doc: doc}, nil
}

func (c *comicInfo) metadata() Metadata {
	return Metadata{
		Title:     c.line("Title"),
		Series:    c.line("Series"),
		Number:    c.line("Number"),
		Volume:    c.volume(),
		Writers:   c.list("Writer"),
		Summary:   strings.TrimSpace(c.text("Summary")),
		Publisher: c.line("Publisher"),
		Genres:    c.list("Genre"),
		Language:  c.line("LanguageISO"),
		Date:      Date{Year: c.datePart("Year"), Month: c.datePart("Month"), Day: c.datePart("Day")},
	}
}

func (c *comicInfo) elements(name string) []*etree.Element {
	return slices.DeleteFunc(c.doc.Root().ChildElements(), func(e *etree.Element) bool {
		return e.Space != "" || !strings.EqualFold(e.Tag, name)
	})
}

func (c *comicInfo) text(name string) string {
	if els := c.elements(name); len(els) > 0 {
		return xmltree.Text(els[0])
	}

	return ""
}

func (c *comicInfo) line(name string) string {
	return collapse(c.text(name))
}

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// list splits on commas, the only separator the format has. A name that holds
// one reads as two.
func (c *comicInfo) list(name string) []string {
	var out []string

	for v := range strings.SplitSeq(c.line(name), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}

	return out
}

const noVolume = "-1"

// volume reads -1 as none, since that is the schema's default. Number has no
// such default, so an issue "-1" is kept.
func (c *comicInfo) volume() string {
	if v := c.line("Volume"); v != noVolume {
		return v
	}

	return ""
}

func (c *comicInfo) datePart(name string) int {
	n, err := strconv.Atoi(c.line(name))
	if err != nil {
		return 0
	}

	return max(n, 0)
}

// set gives the root one name element holding v, or none if v is "". A repeat
// is removed, since readers differ on which one they take.
func (c *comicInfo) set(name, v string) {
	els := c.elements(name)

	if v != "" {
		if len(els) == 0 {
			els = append(els, c.insert(name))
		}

		for len(els[0].Child) > 0 {
			els[0].RemoveChildAt(0)
		}

		els[0].SetText(v)
		els = els[1:]
	}

	for _, e := range els {
		remove(e)
	}
}

// insert adds an empty element on a line of its own, ahead of the first one the
// schema puts after it.
func (c *comicInfo) insert(name string) *etree.Element {
	root, e, at := c.doc.Root(), etree.NewElement(name), 0

	for _, sib := range root.ChildElements() {
		if schemaRank(sib.Tag) > schemaRank(name) {
			break
		}

		at = sib.Index() + 1
	}

	root.InsertChildAt(at, etree.NewText("\n  "))
	root.InsertChildAt(at+1, e)

	return e
}

// schemaRank is -1 for an element the schema does not name.
func schemaRank(tag string) int {
	return slices.IndexFunc(schemaOrder, func(s string) bool { return strings.EqualFold(s, tag) })
}

// remove takes the whitespace before e with it, so repeated edits do not leave
// blank lines behind.
func remove(e *etree.Element) {
	parent, i := e.Parent(), e.Index()
	parent.RemoveChildAt(i)

	if i == 0 {
		return
	}

	if cd, ok := parent.Child[i-1].(*etree.CharData); ok && strings.TrimSpace(cd.Data) == "" {
		parent.RemoveChildAt(i - 1)
	}
}
