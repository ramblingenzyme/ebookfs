package epub

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg" // registers the format SetCover checks a JPEG cover against
	_ "image/png"  // and PNG
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
)

type coverItem struct {
	path      string
	mediaType string
}

// coverFormats maps the media types SetCover can replace in place to
// image.DecodeConfig's format names.
var coverFormats = map[string]string{"image/jpeg": "jpeg", "image/png": "png"}

// Cover returns the cover image, or ErrNoCover if the book has none.
func (b *Book) Cover() ([]byte, error) {
	if b.cover.path == "" {
		return nil, ErrNoCover
	}

	return b.ReadEntry(b.cover.path)
}

// CoverPath returns the cover image's path inside the zip, or "".
func (b *Book) CoverPath() string { return b.cover.path }

// SetCover replaces the cover image at the next Save. The new image is written
// over the existing cover entry, since the manifest keeps pointing at it.
// So the image must be in the same format, and a book with no cover cannot be
// given one.
func (b *Book) SetCover(img []byte) error {
	if b.cover.path == "" {
		return ErrNoCover
	}

	want, ok := coverFormats[b.cover.mediaType]
	if !ok {
		return fmt.Errorf("%w: cover %s is %q, not JPEG or PNG", ErrUneditable, b.cover.path, b.cover.mediaType)
	}

	cfg, got, err := image.DecodeConfig(bytes.NewReader(img))
	if err != nil {
		return fmt.Errorf("%w: cover image: %w", ErrInvalidValue, err)
	}

	if got != want {
		return fmt.Errorf("%w: cover image is %s, but %s holds %s", ErrInvalidValue, got, b.cover.path, want)
	}

	b.newCover = slices.Clone(img)
	b.coverSize = image.Pt(cfg.Width, cfg.Height)

	return nil
}

// findCover takes the first item with §5.9.1's cover-image property, then the
// item §5.9.3's legacy <meta name="cover"> names, then guesses. Only a raster
// image counts, since SetCover writes image bytes over the entry.
func findCover(f *File, p *pkgDoc) coverItem {
	items := p.manifestItems()

	for _, it := range items {
		if slices.Contains(strings.Fields(xmltree.Attr(it, "", "properties")), "cover-image") && isRaster(it) {
			return newCoverItem(f, it)
		}
	}

	for _, m := range p.namedMetas("cover") {
		id := collapse(xmltree.Attr(m, "", "content"))
		for _, it := range items {
			if elementID(it) == id && isRaster(it) {
				return newCoverItem(f, it)
			}
		}
	}

	return guessCover(f, items)
}

// guessCover takes the last raster image whose id contains "cover". Files
// that list a thumbnail beside the cover tend to list the thumbnail first,
// as in cover-thumb then cover.
func guessCover(f *File, items []*etree.Element) coverItem {
	for _, it := range slices.Backward(items) {
		if strings.Contains(strings.ToLower(elementID(it)), "cover") && isRaster(it) {
			return newCoverItem(f, it)
		}
	}

	return coverItem{}
}

func isRaster(item *etree.Element) bool {
	t := mediaType(item)
	return strings.HasPrefix(t, "image/") && t != "image/svg+xml"
}

func newCoverItem(f *File, item *etree.Element) coverItem {
	return coverItem{path: f.resolve(path.Dir(f.pkg), xmltree.Attr(item, "", "href")), mediaType: mediaType(item)}
}

// coverPages returns the pages that may display the cover, in the order to
// try them: what the OPF 2.0 §2.6 guide calls the cover, then the first spine
// item, where reading systems open the book.
func (p *pkgDoc) coverPages(f *File) []string {
	dir := path.Dir(f.pkg)

	var hrefs []string

	if g := p.child("guide"); g != nil {
		for _, ref := range xmltree.Children(g, p.ns(), "reference") {
			if strings.EqualFold(collapse(xmltree.Attr(ref, "", "type")), "cover") {
				hrefs = append(hrefs, xmltree.Attr(ref, "", "href"))
			}
		}
	}

	if item := p.firstSpineItem(); item != nil {
		hrefs = append(hrefs, xmltree.Attr(item, "", "href"))
	}

	pages := make([]string, len(hrefs))
	for i, h := range hrefs {
		pages[i] = f.resolve(dir, h)
	}

	return pages
}

func (p *pkgDoc) firstSpineItem() *etree.Element {
	s := p.child("spine")
	if s == nil {
		return nil
	}

	refs := xmltree.Children(s, p.ns(), "itemref")
	if len(refs) == 0 {
		return nil
	}

	idref := collapse(xmltree.Attr(refs[0], "", "idref"))
	for _, it := range p.manifestItems() {
		if elementID(it) == idref {
			return it
		}
	}

	return nil
}

// refitCoverPage returns the first readable cover page that shows the cover
// image, resized to the new image. ok is false if there is none.
func (b *Book) refitCoverPage(p *pkgDoc, skip func(string) bool) (name string, page []byte, ok bool) {
	for _, name := range p.coverPages(b.File) {
		if name == "" || skip(name) {
			continue
		}

		data, err := b.read(name, maxEntrySize)
		if err != nil {
			continue
		}

		doc, err := xmltree.ParseXHTML(data)
		if err != nil {
			continue
		}

		if !refit(doc.Root(), path.Dir(name), b.cover.path, b.coverSize) {
			continue
		}

		out, err := doc.WriteToBytes()
		if err != nil {
			continue
		}

		return name, out, true
	}

	return "", nil, false
}

// refit sizes every img or svg image under root that shows cover. A width or
// height in pixels takes the new size; a percentage is left to scale. An
// enclosing svg's viewBox takes the new size too. It reports whether root
// shows cover at all.
func refit(root *etree.Element, dir, cover string, size image.Point) bool {
	found := false

	for _, el := range root.FindElements("//*") {
		if !showsImage(el, dir, cover) {
			continue
		}

		found = true

		setPixels(el, "width", size.X)
		setPixels(el, "height", size.Y)

		for svg := el.Parent(); svg != nil; svg = svg.Parent() {
			if svg.Tag == "svg" && xmltree.HasAttr(svg, "", "viewBox") {
				svg.CreateAttr("viewBox", fmt.Sprintf("0 0 %d %d", size.X, size.Y))
				break
			}
		}
	}

	return found
}

func showsImage(el *etree.Element, dir, cover string) bool {
	var ref string

	switch el.Tag {
	case "img":
		ref = xmltree.Attr(el, "", "src")
	case "image":
		if a := findLegacyAttr(el, "href"); a != nil {
			ref = a.Value
		}
	default:
		return false
	}

	ref, _, _ = strings.Cut(collapse(ref), "#")
	if ref == "" {
		return false
	}

	for _, name := range entryNames(ref) {
		if path.Join(dir, name) == cover {
			return true
		}
	}

	return false
}

func setPixels(el *etree.Element, attr string, n int) {
	a := el.SelectAttr(attr)
	if a == nil || strings.HasSuffix(strings.TrimSpace(a.Value), "%") {
		return
	}

	a.Value = strconv.Itoa(n)
}
