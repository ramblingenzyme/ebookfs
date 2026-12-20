package pdf

import (
	"bytes"
)

const (
	maxRefDepth = 32
	// maxStream bounds a stream's raw and decoded size alike.
	maxStream = 32 << 20
)

// objStm is a decoded §7.5.7 object stream.
type objStm struct {
	data  []byte
	first int
	nums  []int64
	offs  []int64
}

func (f *File) resolve(o object) (object, error) {
	for range maxRefDepth {
		r, ok := o.(ref)
		if !ok {
			return o, nil
		}

		var err error
		if o, err = f.object(r); err != nil {
			return nil, err
		}
	}

	if _, ok := o.(ref); !ok {
		return o, nil
	}

	return nil, malformed("reference chain deeper than %d", maxRefDepth)
}

// object reads one indirect object. §7.3.10 resolves a reference to a
// missing object, or one of another generation, to null.
func (f *File) object(r ref) (object, error) {
	e := f.xref[r.num]

	switch {
	case e.kind == 1 && e.gen == int64(r.gen):
		return f.objectAt(r.num, e.off)
	case e.kind == 2 && r.gen == 0:
		return f.compressed(r.num, e)
	}

	return nil, nil
}

func (f *File) objectAt(num int, stated int64) (object, error) {
	at, err := f.offset(stated)
	if err != nil {
		return nil, err
	}

	var o object

	err = f.parseAt(at, func(p *parser) error {
		var got int

		got, o, err = p.indirect(at)
		if err == nil && got != num {
			return malformed("cross-reference entry for object %d points at object %d", num, got)
		}

		return err
	})

	return o, err
}

func (f *File) compressed(num int, e entry) (object, error) {
	s, err := f.objStm(int(e.off))
	if err != nil {
		return nil, err
	}

	if e.gen >= int64(len(s.offs)) || s.nums[e.gen] != int64(num) {
		return nil, malformed("cross-reference entry for object %d points outside object stream %d", num, e.off)
	}

	p := &parser{buf: s.data[int64(s.first)+s.offs[e.gen]:], whole: true}

	return p.object()
}

// objStm decodes an object stream once. An object stream whose Length or
// filters lead back into itself is malformed.
func (f *File) objStm(num int) (*objStm, error) {
	if s, ok := f.objStms[num]; ok {
		return s, nil
	}

	if f.opening[num] {
		return nil, malformed("object stream %d refers to itself", num)
	}

	f.opening[num] = true
	defer delete(f.opening, num)

	e := f.xref[num]
	if e.kind != 1 {
		return nil, malformed("object stream %d is not in the file", num)
	}

	o, err := f.objectAt(num, e.off)
	if err != nil {
		return nil, err
	}

	st, ok := o.(*stream)
	if !ok {
		return nil, malformed("object stream %d is not a stream", num)
	}

	data, err := f.decode(st)
	if err != nil {
		return nil, err
	}

	s, err := parseObjStm(st.dict, data)
	if err != nil {
		return nil, err
	}

	f.objStms[num] = s

	return s, nil
}

// parseObjStm reads the N pairs of object number and offset before First.
func parseObjStm(d dict, data []byte) (*objStm, error) {
	n, okN := d["N"].(int64)
	first, okF := d["First"].(int64)

	if !okN || !okF || first < 0 || first > int64(len(data)) {
		return nil, malformed("bad object stream N or First")
	}

	s := &objStm{data: data, first: int(first)}
	p := &parser{buf: data[:first], whole: true}

	for range n {
		num, err := p.integer()
		if err != nil {
			return nil, err
		}

		off, err := p.integer()
		if err != nil {
			return nil, err
		}

		if off < 0 || off > int64(len(data))-first {
			return nil, malformed("object stream offset %d is outside the stream", off)
		}

		s.nums, s.offs = append(s.nums, num), append(s.offs, off)
	}

	return s, nil
}

// raw returns a stream's undecoded data. A Length that does not end at an
// endstream keyword is wrong, so the data runs to the next endstream.
func (f *File) raw(s *stream) ([]byte, error) {
	length, err := f.resolve(s.dict["Length"])
	if err != nil {
		return nil, err
	}

	if n, ok := length.(int64); ok && n >= 0 && n <= maxStream {
		buf, err := f.read(s.at, n+32)
		if err != nil {
			return nil, err
		}

		if int64(len(buf)) >= n {
			rest := bytes.TrimLeft(buf[n:], "\x00\t\n\f\r ")
			if bytes.HasPrefix(rest, []byte("endstream")) {
				return buf[:n], nil
			}
		}
	}

	buf, err := f.read(s.at, maxStream+int64(len("\nendstream")))
	if err != nil {
		return nil, err
	}

	data, _, found := bytes.Cut(buf, []byte("endstream"))
	if !found {
		return nil, malformed("stream at offset %d has no endstream", s.at-f.base)
	}

	data = bytes.TrimSuffix(data, []byte("\n"))

	return bytes.TrimSuffix(data, []byte("\r")), nil
}
