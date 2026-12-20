package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
)

const (
	headerWindow = 1 << 10
	// tailWindow is how far from the end startxref is searched for. §7.5.5
	// puts it last, but trailing junk and null padding are common.
	tailWindow  = 4 << 10
	maxSections = 1000
	maxEntries  = 1 << 22
)

// File is an open PDF whose header, cross-reference sections and trailer
// have been read. No object has been resolved; Open does that.
type File struct {
	file   *os.File
	owned  bool
	path   string
	size   int64
	closed bool

	// base is added to every offset the file states: 0, or the header's
	// position when the offsets count from there.
	base      int64
	startxref int64
	// streamForm is set when the newest section is a cross-reference stream.
	streamForm bool
	trailer    dict
	xref       map[int]entry

	objStms map[int]*objStm
	opening map[int]bool
}

// entry is a cross-reference entry (§7.5.4, §7.5.8.3). For kind 1, off is a
// byte offset; for kind 2, off is the object stream's number and gen the
// index within it. Kind 0 is free, and hides older entries for the number.
type entry struct {
	kind byte
	off  int64
	gen  int64
}

// OpenFile opens the PDF at path without reading its metadata.
func OpenFile(path string) (_ *File, err error) {
	osf, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			osf.Close()
		}
	}()

	f, err := OpenFromFile(osf, path)
	if err != nil {
		return nil, err
	}

	f.owned = true

	return f, nil
}

// OpenFromFile opens the PDF from an already-open file. The caller retains
// ownership of f; on error, f is left open. The path is used only for error
// messages and may be empty.
func OpenFromFile(f *os.File, path string) (*File, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}

	pf := &File{file: f, path: path, size: fi.Size()}
	if err := pf.readStructure(); err != nil {
		if path != "" {
			return nil, fmt.Errorf("%s: %w", path, err)
		}

		return nil, err
	}

	return pf, nil
}

// Close closes the file. Calling it again returns ErrClosed.
func (f *File) Close() error {
	if f.closed {
		return ErrClosed
	}

	f.closed = true
	if f.owned {
		return f.file.Close()
	}

	return nil
}

// Closed reports whether Close has been called. A handle often outlives the
// document it was opened for, so a wrapper needs to tell a closed file apart
// from its own reasons for returning nothing.
func (f *File) Closed() bool { return f.closed }

// ReadAt implements io.ReaderAt on the raw bytes of the PDF file.
func (f *File) ReadAt(p []byte, off int64) (int, error) {
	if f.closed {
		return 0, ErrClosed
	}

	return f.file.ReadAt(p, off)
}

// readStructure reads the header, then the sections from startxref. The
// stated offsets count from the file's start, or from the header after junk
// a mailer prepended. Whichever reads is right.
func (f *File) readStructure() error {
	head, err := f.read(0, headerWindow)
	if err != nil {
		return err
	}

	header := bytes.Index(head, []byte("%PDF-"))
	if header < 0 {
		return malformed("no %%PDF- header in the first %d bytes", headerWindow)
	}

	if f.startxref, err = f.findStartxref(); err != nil {
		return err
	}

	err = f.readSections()
	if err != nil && header > 0 {
		f.base = int64(header)
		if f.readSections() == nil {
			return nil
		}
	}

	return err
}

func (f *File) findStartxref() (int64, error) {
	at := max(f.size-tailWindow, 0)

	tail, err := f.read(at, tailWindow)
	if err != nil {
		return 0, err
	}

	i := bytes.LastIndex(tail, []byte("startxref"))
	if i < 0 {
		return 0, malformed("no startxref")
	}

	p := &parser{buf: tail[i+len("startxref"):], whole: true}

	return p.integer()
}

// readSections follows the Prev chain from startxref, newest first, so an
// entry already set came from a newer section and stands.
func (f *File) readSections() error {
	f.xref, f.trailer = map[int]entry{}, dict{}
	f.objStms, f.opening = map[int]*objStm{}, map[int]bool{}
	seen, budget := map[int64]bool{}, maxEntries

	for off, n := f.startxref, 0; ; n++ {
		if n == maxSections {
			return malformed("more than %d cross-reference sections", maxSections)
		}

		if seen[off] {
			return malformed("cross-reference loop at offset %d", off)
		}

		seen[off] = true

		trailer, isStream, err := f.readSection(off, &budget)
		if err != nil {
			return err
		}

		if n == 0 {
			f.streamForm = isStream
		}

		f.inherit(trailer)

		prev, ok := trailer["Prev"].(int64)
		if !ok {
			break
		}

		off = prev
	}

	if _, ok := f.trailer["Root"].(ref); !ok {
		return malformed("trailer has no Root")
	}

	return nil
}

// inherit fills in the trailer entries no newer section stated.
func (f *File) inherit(trailer dict) {
	for k, v := range trailer {
		if _, ok := f.trailer[k]; !ok && k != "Prev" && k != "XRefStm" {
			f.trailer[k] = v
		}
	}
}

// readSection reads the table or stream at off. A hybrid table's XRefStm
// stream (§7.5.8.4) ranks below the table and above older sections.
func (f *File) readSection(off int64, budget *int) (trailer dict, isStream bool, err error) {
	at, err := f.offset(off)
	if err != nil {
		return nil, false, err
	}

	err = f.parseAt(at, func(p *parser) error {
		if kw, err := p.keyword(); err != nil || kw != "xref" {
			p.pos = 0
			isStream = true
			trailer, err = f.xrefStream(p, at, budget)

			return err
		}

		trailer, err = f.xrefTable(p, budget)

		return err
	})
	if err != nil || isStream {
		return trailer, isStream, err
	}

	if stm, ok := trailer["XRefStm"].(int64); ok {
		at, err := f.offset(stm)
		if err != nil {
			return nil, false, err
		}

		err = f.parseAt(at, func(p *parser) error {
			_, err := f.xrefStream(p, at, budget)
			return err
		})
		if err != nil {
			return nil, false, err
		}
	}

	return trailer, false, nil
}

func (f *File) offset(stated int64) (int64, error) {
	at := stated + f.base
	if stated < 0 || at >= f.size {
		return 0, malformed("offset %d is outside the file", stated)
	}

	return at, nil
}

// xrefTable reads a §7.5.4 table after its xref keyword. Entries are read
// as tokens, so the 19-byte entries some writers produce read too.
func (f *File) xrefTable(p *parser, budget *int) (dict, error) {
	for {
		kw, err := p.keyword()
		if err != nil {
			return nil, err
		}

		if kw == "trailer" {
			break
		}

		if err := f.subsection(p, kw, budget); err != nil {
			return nil, err
		}
	}

	o, err := p.object()
	if err != nil {
		return nil, err
	}

	trailer, ok := o.(dict)
	if !ok {
		return nil, malformed("trailer is not a dictionary")
	}

	return trailer, nil
}

func (f *File) subsection(p *parser, first string, budget *int) error {
	start, err1 := strconv.ParseInt(first, 10, 32)

	kw, err := p.keyword()
	if err != nil {
		return err
	}

	count, err2 := strconv.ParseInt(kw, 10, 32)
	if err1 != nil || err2 != nil || start < 0 || count < 0 || count > int64(*budget) {
		return malformed("bad cross-reference subsection %s %s", first, kw)
	}

	*budget -= int(count)

	for num := int(start); num < int(start+count); num++ {
		if err := f.tableEntry(p, num); err != nil {
			return err
		}
	}

	return nil
}

func (f *File) tableEntry(p *parser, num int) error {
	var fields [3]string

	for i := range fields {
		kw, err := p.keyword()
		if err != nil {
			return err
		}

		fields[i] = kw
	}

	off, err1 := strconv.ParseInt(fields[0], 10, 64)
	gen, err2 := strconv.ParseInt(fields[1], 10, 32)

	if err1 != nil || err2 != nil {
		return malformed("bad cross-reference entry for object %d", num)
	}

	e := entry{kind: 1, off: off, gen: gen}

	switch fields[2] {
	case "n":
	case "f":
		e = entry{}
	default:
		return malformed("cross-reference entry type %q for object %d", fields[2], num)
	}

	if _, ok := f.xref[num]; !ok {
		f.xref[num] = e
	}

	return nil
}

// xrefStream reads a §7.5.8 cross-reference stream, whose dictionary is also
// the section's trailer.
func (f *File) xrefStream(p *parser, at int64, budget *int) (dict, error) {
	_, o, err := p.indirect(at)
	if err != nil {
		return nil, err
	}

	s, ok := o.(*stream)
	if !ok || s.dict["Type"] != name("XRef") {
		return nil, malformed("offset %d holds neither a cross-reference table nor stream", at-f.base)
	}

	w, err := xrefWidths(s.dict["W"])
	if err != nil {
		return nil, err
	}

	index, err := xrefIndex(s.dict, budget)
	if err != nil {
		return nil, err
	}

	data, err := f.decode(s)
	if err != nil {
		return nil, err
	}

	width := w[0] + w[1] + w[2]

	for i := 0; i < len(index); i += 2 {
		for num := index[i]; num < index[i]+index[i+1]; num++ {
			if len(data) < width {
				return nil, malformed("cross-reference stream is shorter than its Index")
			}

			f.streamEntry(num, data[:width], w)
			data = data[width:]
		}
	}

	return s.dict, nil
}

func xrefWidths(o object) ([3]int, error) {
	var w [3]int

	a, ok := o.(array)
	if !ok || len(a) != 3 {
		return w, malformed("bad cross-reference stream W %v", o)
	}

	for i, e := range a {
		n, ok := e.(int64)
		if !ok || n < 0 || n > 8 {
			return w, malformed("bad cross-reference stream W %v", o)
		}

		w[i] = int(n)
	}

	return w, nil
}

// xrefIndex reads Index as start and count pairs, defaulting to [0 Size].
func xrefIndex(d dict, budget *int) ([]int, error) {
	a, ok := d["Index"].(array)
	if !ok {
		a = array{int64(0), d["Size"]}
	}

	if len(a)%2 != 0 {
		return nil, malformed("bad cross-reference stream Index %v", a)
	}

	index := make([]int, len(a))

	for i, e := range a {
		n, ok := e.(int64)
		if !ok || n < 0 || n > 1<<31 {
			return nil, malformed("bad cross-reference stream Index %v", a)
		}

		if i%2 == 1 {
			if n > int64(*budget) {
				return nil, malformed("more than %d cross-reference entries", maxEntries)
			}

			*budget -= int(n)
		}

		index[i] = int(n)
	}

	return index, nil
}

// streamEntry decodes one row. A type field of width 0 means type 1, and
// §7.5.8.3 reads an unknown type as a reference to null.
func (f *File) streamEntry(num int, row []byte, w [3]int) {
	var fields [3]uint64

	for i, n := range w {
		for _, c := range row[:n] {
			fields[i] = fields[i]<<8 | uint64(c)
		}

		row = row[n:]
	}

	if w[0] == 0 {
		fields[0] = 1
	}

	if _, ok := f.xref[num]; ok || fields[0] > 2 || fields[1] > 1<<62 || fields[2] > 1<<62 {
		return
	}

	f.xref[num] = entry{kind: byte(fields[0]), off: int64(fields[1]), gen: int64(fields[2])}
}

// read reads up to n bytes at off, fewer at the end of the file.
func (f *File) read(off, n int64) ([]byte, error) {
	buf := make([]byte, max(min(n, f.size-off), 0))

	if _, err := f.file.ReadAt(buf, off); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}

	return buf, nil
}

// parseAt runs fn over a window of the file from off, doubling the window
// each time fn runs off its end, until the window reaches the end of the
// file.
func (f *File) parseAt(off int64, fn func(*parser) error) error {
	for n := int64(4 << 10); ; n *= 2 {
		buf, err := f.read(off, n)
		if err != nil {
			return err
		}

		err = fn(&parser{buf: buf, whole: off+int64(len(buf)) == f.size})
		if !errors.Is(err, errShort) {
			return err
		}
	}
}
