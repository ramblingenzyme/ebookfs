package pdf

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
)

// writer lays out the objects of an incremental update after the original
// file's bytes, then the section and trailer that index them (§7.5.6).
type writer struct {
	f    *File
	next int
	buf  []byte
	// at is the file offset of buf[0].
	at   int64
	objs []written
}

type written struct {
	ref
	off int64 // as the file states offsets, from base
}

// newWriter begins the update on a line of its own, since a file need not
// end with an end-of-line marker.
func newWriter(f *File, next int) *writer {
	w := &writer{f: f, next: next, at: f.size}

	last, err := f.read(f.size-1, 1)
	if err != nil || len(last) == 0 || last[0] != '\n' && last[0] != '\r' {
		w.buf = append(w.buf, '\n')
	}

	return w
}

func (w *writer) newRef() ref {
	w.next++
	return ref{num: w.next - 1}
}

// add writes o as object r. A stream's data is data, written unfiltered.
func (w *writer) add(r ref, o object, data []byte) {
	w.objs = append(w.objs, written{r, w.offset()})
	w.buf = fmt.Appendf(w.buf, "%d %d obj\n", r.num, r.gen)

	if s, ok := o.(*stream); ok {
		s.dict["Length"] = int64(len(data))
		w.buf = appendObject(w.buf, s.dict)
		w.buf = append(w.buf, "\nstream\n"...)
		w.buf = append(w.buf, data...)
		w.buf = append(w.buf, "\nendstream"...)
	} else {
		w.buf = appendObject(w.buf, o)
	}

	w.buf = append(w.buf, "\nendobj\n"...)
}

func (w *writer) offset() int64 {
	return w.at + int64(len(w.buf)) - w.f.base
}

// finish writes the section in the form the file's newest section uses, so
// a reader that handles only tables can still read a file that has only
// tables.
func (w *writer) finish(trailer dict, streamForm bool) []byte {
	xref := w.offset()

	if streamForm {
		w.xrefStream(trailer, xref)
	} else {
		w.xrefTable(trailer)
	}

	return fmt.Appendf(w.buf, "startxref\n%d\n%%%%EOF\n", xref)
}

func (w *writer) xrefTable(trailer dict) {
	slices.SortFunc(w.objs, func(a, b written) int { return cmp.Compare(a.num, b.num) })

	w.buf = append(w.buf, "xref\n"...)
	for _, o := range w.objs {
		w.buf = fmt.Appendf(w.buf, "%d 1\n%010d %05d n \n", o.num, o.off, o.gen)
	}

	w.buf = append(w.buf, "trailer\n"...)
	w.buf = append(appendObject(w.buf, trailer), '\n')
}

// xrefStream writes a §7.5.8 stream that indexes itself too.
func (w *writer) xrefStream(trailer dict, xref int64) {
	self := w.newRef()
	trailer["Size"] = int64(w.next)
	all := append(slices.Clone(w.objs), written{self, xref})
	slices.SortFunc(all, func(a, b written) int { return cmp.Compare(a.num, b.num) })

	width := (len(strconv.FormatInt(xref, 16)) + 1) / 2

	var index array

	var rows []byte

	for _, o := range all {
		index = append(index, int64(o.num), int64(1))
		rows = append(rows, 1)

		for i := width - 1; i >= 0; i-- {
			rows = append(rows, byte(o.off>>(8*i)))
		}

		rows = append(rows, byte(o.gen>>8), byte(o.gen))
	}

	trailer["Type"] = name("XRef")
	trailer["W"] = array{int64(1), int64(width), int64(2)}
	trailer["Index"] = index

	w.add(self, &stream{dict: trailer}, rows)
}
