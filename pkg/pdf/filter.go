package pdf

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"encoding/hex"
	"io"
)

// abbreviations are the §8.9.7 inline-image filter names, which some writers
// use in streams too.
var abbreviations = map[name]name{"AHx": "ASCIIHexDecode", "A85": "ASCII85Decode", "Fl": "FlateDecode"}

func (f *File) decode(s *stream) ([]byte, error) {
	data, err := f.raw(s)
	if err != nil {
		return nil, err
	}

	filters, err := f.resolve(s.dict["Filter"])
	if err != nil {
		return nil, err
	}

	parms, err := f.resolve(s.dict["DecodeParms"])
	if err != nil {
		return nil, err
	}

	fa, isArray := filters.(array)
	if !isArray {
		fa, parms = array{filters}, array{parms}
	}

	pa, _ := parms.(array)

	for i, o := range fa {
		filter, ok := o.(name)
		if !ok {
			continue
		}

		var p dict

		if i < len(pa) {
			r, err := f.resolve(pa[i])
			if err != nil {
				return nil, err
			}

			p, _ = r.(dict)
		}

		if data, err = unfilter(filter, p, data); err != nil {
			return nil, err
		}
	}

	return data, nil
}

func unfilter(filter name, p dict, data []byte) ([]byte, error) {
	if long, ok := abbreviations[filter]; ok {
		filter = long
	}

	switch filter {
	case "FlateDecode":
		out, err := inflate(data)
		if err != nil {
			return nil, err
		}

		return unpredict(p, out)
	case "ASCIIHexDecode":
		return unhex(data)
	case "ASCII85Decode":
		return un85(data)
	}

	return nil, malformed("unsupported filter %s", filter)
}

// inflate keeps whatever decoded before an error, since a truncated stream
// usually still holds most of its data.
func inflate(data []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, malformed("bad Flate stream: %v", err)
	}

	out, err := io.ReadAll(io.LimitReader(zr, maxStream+1))
	if len(out) > maxStream {
		return nil, malformed("stream decodes past %d bytes", maxStream)
	}

	if err != nil && len(out) == 0 {
		return nil, malformed("bad Flate stream: %v", err)
	}

	return out, nil
}

func unhex(data []byte) ([]byte, error) {
	if i := bytes.IndexByte(data, '>'); i >= 0 {
		data = data[:i]
	}

	digits := bytes.Map(func(r rune) rune {
		if r < 0x80 && isSpace(byte(r)) {
			return -1
		}

		return r
	}, data)
	if len(digits)%2 == 1 {
		digits = append(digits, '0')
	}

	out := make([]byte, len(digits)/2)
	if _, err := hex.Decode(out, digits); err != nil {
		return nil, malformed("bad ASCIIHex stream: %v", err)
	}

	return out, nil
}

func un85(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(bytes.TrimLeft(data, "\x00\t\n\f\r "), []byte("<~"))
	if i := bytes.Index(data, []byte("~>")); i >= 0 {
		data = data[:i]
	}

	out := make([]byte, 4*len(data))

	n, _, err := ascii85.Decode(out, data, true)
	if err != nil {
		return nil, malformed("bad ASCII85 stream: %v", err)
	}

	return out[:n], nil
}

// unpredict undoes a §7.4.4.4 predictor: TIFF predictor 2, or the PNG
// predictors 10 to 15, which tag each row with its own filter type.
func unpredict(p dict, data []byte) ([]byte, error) {
	predictor := intParm(p, "Predictor", 1)
	if predictor == 1 {
		return data, nil
	}

	colors, bpc, columns := intParm(p, "Colors", 1), intParm(p, "BitsPerComponent", 8), intParm(p, "Columns", 1)
	if colors < 1 || colors > 32 || columns < 1 || columns > maxStream || bpc != 8 {
		return nil, malformed("unsupported predictor parameters %v", p)
	}

	bpp, row := int(colors), int(colors*columns)

	switch {
	case predictor == 2:
		return untiff(data, bpp, row), nil
	case predictor >= 10 && predictor <= 15:
		return unpng(data, bpp, row)
	}

	return nil, malformed("unsupported predictor %d", predictor)
}

func untiff(data []byte, bpp, row int) []byte {
	for start := 0; start < len(data); start += row {
		line := data[start:min(start+row, len(data))]
		for i := bpp; i < len(line); i++ {
			line[i] += line[i-bpp]
		}
	}

	return data
}

func unpng(data []byte, bpp, row int) ([]byte, error) {
	out := make([]byte, 0, len(data))
	prev := make([]byte, row)

	for len(data) > 0 {
		kind, line := data[0], data[1:min(row+1, len(data))]
		data = data[len(line)+1:]

		cur := make([]byte, row)
		copy(cur, line)

		for i := range cur {
			var a, c byte
			if i >= bpp {
				a, c = cur[i-bpp], prev[i-bpp]
			}

			switch kind {
			case 0:
			case 1:
				cur[i] += a
			case 2:
				cur[i] += prev[i]
			case 3:
				cur[i] += byte((int(a) + int(prev[i])) / 2)
			case 4:
				cur[i] += paeth(a, prev[i], c)
			default:
				return nil, malformed("bad PNG row filter %d", kind)
			}
		}

		out = append(out, cur[:len(line)]...)
		prev = cur
	}

	return out, nil
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))

	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}

	return c
}

func abs(n int) int { return max(n, -n) }

func intParm(p dict, key name, def int64) int64 {
	if n, ok := p[key].(int64); ok {
		return n
	}

	return def
}
