package pdf

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
)

// Save writes the fields that changed since Open. If nothing changed, the file
// is not touched, and no modification date is updated.
//
// Save appends an incremental update holding a new information dictionary
// and XMP packet, and the catalog when it changes. Every field is written to
// each place that disagrees with the Book, not only the fields that changed,
// since the new modification dates decide which place a reader trusts. The
// update sets the information dictionary's ModDate and the packet's ModifyDate
// and MetadataDate to the same instant, as §14.3.4 requires, and gives the
// file a new second ID (§14.4).
//
// The write is atomic. Save builds a SaveTempPattern file next to the
// original, checks that it opens and reads back the Book's metadata, then
// renames it over the original. If any step fails, the original is unchanged.
//
// After Save, the Book reads from the new file, and a later Save compares
// against the values just written.
func (b *Book) Save() error {
	if b.File == nil || b.closed {
		return ErrClosed
	}

	want := b.normalized()
	if reflect.DeepEqual(want, b.saved) {
		return nil
	}

	if err := checkText(want); err != nil {
		return err
	}

	if err := b.editable(); err != nil {
		return err
	}

	update, err := b.update(want, time.Now())
	if err != nil {
		return err
	}

	nb, err := b.replace(update, want)
	if err != nil {
		return fmt.Errorf("%s: %w", b.path, err)
	}

	b.file.Close()

	*b.File = *nb.File
	nb.File = b.File
	*b = *nb

	return nil
}

func checkText(m Metadata) error {
	var vs []string
	for _, f := range fields {
		vs = append(vs, f.get(&m)...)
	}

	if m.Series != nil {
		vs = append(vs, m.Series.Name, m.Series.Index)
	}

	for _, v := range vs {
		if err := xmltree.CheckText(v); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidValue, err)
		}
	}

	return nil
}

// editable refuses a signed or certified document (ADR 0033), and a packet
// that could not be read.
func (b *Book) editable() error {
	if _, ok := b.catalog["Perms"]; ok {
		return fmt.Errorf("%w: the pdf is certified (catalog Perms) and an edit would void it", ErrUneditable)
	}

	form, err := b.resolve(b.catalog["AcroForm"])
	if err != nil {
		return err
	}

	if d, ok := form.(dict); ok {
		flags, err := b.resolve(d["SigFlags"])
		if err != nil {
			return err
		}

		// §12.7.3 Table 225: bit 1 is SignaturesExist.
		if n, ok := flags.(int64); ok && n&1 != 0 {
			return fmt.Errorf("%w: the pdf is signed (AcroForm SigFlags) and an edit would show it as changed after signing", ErrUneditable)
		}
	}

	if b.packetErr != nil {
		return fmt.Errorf("%w: the xmp packet cannot be read, and rewriting it would lose what it holds: %w", ErrUneditable, b.packetErr)
	}

	return nil
}

// replace writes the file with update appended beside the original, checks
// that it reads back want, and renames it into place.
func (b *Book) replace(update []byte, want Metadata) (_ *Book, err error) {
	tmp, err := os.CreateTemp(filepath.Dir(b.path), SaveTempPattern)
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()

	if err := b.writeTemp(tmp, update); err != nil {
		return nil, err
	}

	f, err := OpenFromFile(tmp, tmp.Name())
	if err != nil {
		return nil, fmt.Errorf("the update does not read back: %w", err)
	}

	nb, err := read(f)
	if err != nil {
		return nil, fmt.Errorf("the update does not read back: %w", err)
	}

	if !reflect.DeepEqual(nb.Metadata, want) {
		return nil, fmt.Errorf("the update reads back %+v, not %+v", nb.Metadata, want)
	}

	if err := atomicfs.Rename(tmp.Name(), b.path); err != nil {
		return nil, err
	}

	f.owned, f.path = true, b.path

	return nb, nil
}

// writeTemp writes the original's bytes then update to tmp, with the
// original's permissions.
func (b *Book) writeTemp(tmp *os.File, update []byte) error {
	fi, err := b.file.Stat()
	if err != nil {
		return err
	}

	if _, err := io.Copy(tmp, io.NewSectionReader(b.file, 0, b.size)); err != nil {
		return err
	}

	if _, err := tmp.Write(update); err != nil {
		return err
	}

	if err := tmp.Chmod(fi.Mode().Perm()); err != nil {
		return err
	}

	return tmp.Sync()
}

// update builds the incremental update (§7.5.6) that brings each store in
// line with want.
func (b *Book) update(want Metadata, now time.Time) ([]byte, error) {
	w := newWriter(b.File, b.nextNumber())
	trailer := b.updateTrailer()
	catalog := maps.Clone(b.catalog)

	xmp, err := b.writePacket(want, now)
	if err != nil {
		return nil, err
	}

	meta, ok := catalog["Metadata"].(ref)
	if !ok || b.packet == nil {
		meta = w.newRef()
		catalog["Metadata"] = meta
	}

	w.add(meta, &stream{dict: dict{"Type": name("Metadata"), "Subtype": name("XML")}}, xmp)

	info, ok := trailer["Info"].(ref)
	if !ok || b.info == nil {
		info = w.newRef()
		trailer["Info"] = info
	}

	w.add(info, b.writeInfo(want, now), nil)

	b.writeEntries(catalog, true, want)

	if !reflect.DeepEqual(catalog, b.catalog) {
		w.add(trailer["Root"].(ref), catalog, nil)
	}

	trailer["Size"] = int64(w.next)

	return w.finish(trailer, b.streamForm), nil
}

// sectionKeys are the entries a trailer holds as a cross-reference stream
// (Table 5, Table 17) or hybrid table (Table 19), which an update states
// anew for its own section.
var sectionKeys = []name{
	"Length", "Filter", "DecodeParms", "F", "FFilter", "FDecodeParms", "DL",
	"Type", "Size", "Index", "Prev", "W", "XRefStm",
}

// updateTrailer carries over every other entry, as §7.5.6 requires, with a
// new second ID when the file has two (§14.4).
func (b *Book) updateTrailer() dict {
	trailer := maps.Clone(b.trailer)
	for _, k := range sectionKeys {
		delete(trailer, k)
	}

	trailer["Prev"] = b.startxref

	if id, ok := trailer["ID"].(array); ok && len(id) == 2 {
		second := make([]byte, 16)
		_, _ = rand.Read(second) // crypto/rand.Read never fails

		trailer["ID"] = array{id[0], pdfString(second)}
	}

	return trailer
}

// writePacket returns the packet with every property that disagrees with
// want replaced, and the dates set to now.
func (b *Book) writePacket(want Metadata, now time.Time) ([]byte, error) {
	p := b.packet
	if p == nil {
		var err error
		if p, err = parsePacket([]byte(emptyPacket)); err != nil {
			return nil, err
		}
	} else {
		doc := p.doc.Copy()
		p = &packet{doc: doc}

		if p.rdf = rdfOf(doc); p.rdf == nil {
			return nil, errors.New("the copied packet has no rdf:RDF")
		}
	}

	for _, f := range fields {
		if vs := f.get(&want); !slices.Equal(f.get(&b.inPacket), vs) {
			p.replace(f.ns, f.local, f.form, vs...)
		}
	}

	if !reflect.DeepEqual(b.inPacket.Series, want.Series) {
		p.replaceSeries(want.Series)
	}

	date := now.Format(time.RFC3339)
	p.replace(xmpNS, "ModifyDate", "", date)
	p.replace(xmpNS, "MetadataDate", "", date)

	return p.doc.WriteToBytes()
}

// writeInfo returns the information dictionary with every entry that
// disagrees with want replaced, and ModDate set to now.
func (b *Book) writeInfo(want Metadata, now time.Time) dict {
	info := maps.Clone(b.info)
	if info == nil {
		info = dict{}
	}

	b.writeEntries(info, false, want)
	info["ModDate"] = pdfString(formatPDFDate(now))

	return info
}

// writeEntries sets each entry d holds, the catalog's if inCatalog, that
// disagrees with want. A list is joined as Acrobat joins authors.
func (b *Book) writeEntries(d dict, inCatalog bool, want Metadata) {
	for _, f := range fields {
		if f.entry != "" && f.inCatalog == inCatalog {
			setText(d, f.entry, strings.Join(f.get(&b.inInfo), authorSep), strings.Join(f.get(&want), authorSep))
		}
	}
}

// setText sets d[key] to v unless have, what d already says, matches.
func setText(d dict, key name, have, v string) {
	switch {
	case have == v:
	case v == "":
		delete(d, key)
	default:
		d[key] = encodeText(v)
	}
}

// nextNumber is the lowest object number no section uses.
func (b *Book) nextNumber() int {
	size, _ := b.trailer["Size"].(int64)

	n := int(min(max(size, 0), 1<<31))
	for num := range b.xref {
		n = max(n, num+1)
	}

	return n
}
