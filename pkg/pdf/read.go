package pdf

import (
	"errors"
	"strings"

	"github.com/ramblingenzyme/ebookfs/internal/identifier"
)

func read(f *File) (*Book, error) {
	if _, ok := f.trailer["Encrypt"]; ok {
		return nil, ErrEncrypted
	}

	b := &Book{File: f, ids: identifier.Set{}}

	o, err := f.resolve(f.trailer["Root"])
	if err != nil {
		return nil, err
	}

	var ok bool
	if b.catalog, ok = o.(dict); !ok {
		return nil, malformed("catalog is not a dictionary")
	}

	if o, err = f.resolve(f.trailer["Info"]); err != nil {
		return nil, err
	}

	b.info, _ = o.(dict)

	if err := b.readInfo(); err != nil {
		return nil, err
	}

	b.packet, b.packetErr = b.readPacket()
	if b.packet != nil {
		b.readPacketFields()
	}

	b.Metadata = b.merge()
	b.saved = b.Metadata.clone()

	return b, nil
}

// readInfo reads each field's entry. The dictionary's Author is one string
// with no defined separator, so it becomes a single author.
func (b *Book) readInfo() error {
	for _, f := range fields {
		if f.entry == "" {
			continue
		}

		v, err := b.text(b.entryDict(f), f.entry)
		if err != nil {
			return err
		}

		f.set(&b.inInfo, nonEmpty(v))
	}

	var err error

	b.created, err = b.text(b.info, "CreationDate")

	return err
}

// entryDict is the dictionary holding f's entry.
func (b *Book) entryDict(f field) dict {
	if f.inCatalog {
		return b.catalog
	}

	return b.info
}

// text reads a text string entry. A value of another type counts as none.
func (b *Book) text(d dict, key name) (string, error) {
	o, err := b.resolve(d[key])
	if err != nil {
		return "", err
	}

	s, _ := o.(pdfString)

	return nonBlank(text(s)), nil
}

func (b *Book) readPacket() (*packet, error) {
	o, err := b.resolve(b.catalog["Metadata"])
	if err != nil || o == nil {
		return nil, err
	}

	s, ok := o.(*stream)
	if !ok {
		return nil, errors.New("metadata is not a stream")
	}

	data, err := b.decode(s)
	if err != nil {
		return nil, err
	}

	return parsePacket(data)
}

func (b *Book) readPacketFields() {
	p, m := b.packet, &b.inPacket

	for _, f := range fields {
		if f.single {
			f.set(m, nonEmpty(p.single(f.ns, f.local)))
		} else {
			f.set(m, p.list(f.ns, f.local))
		}
	}

	m.Series = p.series()

	if created := p.single(xmpNS, "CreateDate"); created != "" && (b.created == "" || !b.infoIsNewer()) {
		b.created = created
	}

	b.pubdate = p.single(dcNS, "date")
	if b.pubdate == "" {
		b.pubdate = p.prism("publicationDate")
	}

	p.identifiers(b.ids.Add)
}

// merge applies ADR 0032: the packet's value, or the entry's when the packet
// has none or the dictionary is newer. A newer entry that is the packet's list
// joined says nothing new, so an author list keeps its names apart.
func (b *Book) merge() Metadata {
	m := b.inPacket.clone()
	newer := b.infoIsNewer()

	for _, f := range fields {
		d, x := f.get(&b.inInfo), f.get(&m)
		if len(d) > 0 && (len(x) == 0 || newer && d[0] != strings.Join(x, authorSep)) {
			f.set(&m, d)
		}
	}

	return m
}

// authorSep joins several authors into the dictionary's Author, as Acrobat
// does (ADR 0032).
const authorSep = "; "

// infoIsNewer reports whether the dictionary's ModDate is later than the
// packet's MetadataDate, or else its ModifyDate. Without both dates there is
// no evidence, so the packet stands.
func (b *Book) infoIsNewer() bool {
	if b.packet == nil {
		return false
	}

	mod, err := b.text(b.info, "ModDate")
	if err != nil {
		return false
	}

	infoAt, ok := parsePDFDate(mod)
	if !ok {
		return false
	}

	for _, local := range []string{"MetadataDate", "ModifyDate"} {
		if at, ok := parseXMPDate(b.packet.single(xmpNS, local)); ok {
			return infoAt.After(at)
		}
	}

	return false
}
