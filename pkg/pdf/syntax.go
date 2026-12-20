package pdf

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// The objects of §7.3. A null is a nil object, a boolean a bool, an integer
// an int64 and a real a float64.
type (
	object    any
	name      string
	pdfString string // raw bytes, not decoded text
	array     []object
	dict      map[name]object
	ref       struct{ num, gen int }
)

// stream is a §7.3.8 stream whose data has not been read. at is the file
// offset of its first byte, after the stream keyword's end of line.
type stream struct {
	dict dict
	at   int64
}

// maxDepth bounds how deeply arrays and dictionaries nest, so a file of
// brackets cannot exhaust the stack.
const maxDepth = 100

// errShort reports that a parser ran off the end of a window that is not
// the end of its data, so a wider window may succeed.
var errShort = errors.New("short window")

func malformed(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrNotPDF, fmt.Sprintf(format, args...))
}

// parser reads objects from buf. whole is set when buf holds the rest of its
// data, so running out of buf means the data is truncated.
type parser struct {
	buf   []byte
	pos   int
	whole bool
	depth int
}

func (p *parser) short() error {
	if p.whole {
		return malformed("data ends inside an object")
	}

	return errShort
}

// isSpace and isDelim are §7.2.3's white-space and delimiter characters.
func isSpace(c byte) bool {
	return c == 0 || c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

func isDelim(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}

	return false
}

func isRegular(c byte) bool { return !isSpace(c) && !isDelim(c) }

// skipSpace skips white space and comments, which §7.2.4 treats alike.
func (p *parser) skipSpace() {
	for p.pos < len(p.buf) {
		switch c := p.buf[p.pos]; {
		case isSpace(c):
			p.pos++
		case c == '%':
			for p.pos < len(p.buf) && p.buf[p.pos] != '\n' && p.buf[p.pos] != '\r' {
				p.pos++
			}
		default:
			return
		}
	}
}

// keyword reads a run of regular characters, such as obj or a number.
func (p *parser) keyword() (string, error) {
	p.skipSpace()

	start := p.pos
	for p.pos < len(p.buf) && isRegular(p.buf[p.pos]) {
		p.pos++
	}

	if p.pos == len(p.buf) && !p.whole {
		return "", errShort
	}

	return string(p.buf[start:p.pos]), nil
}

func (p *parser) expect(kw string) error {
	got, err := p.keyword()
	if err != nil {
		return err
	}

	if got != kw {
		return malformed("want %s, found %q", kw, got)
	}

	return nil
}

func (p *parser) integer() (int64, error) {
	tok, err := p.keyword()
	if err != nil {
		return 0, err
	}

	n, err := strconv.ParseInt(tok, 10, 64)
	if err != nil {
		return 0, malformed("want an integer, found %q", tok)
	}

	return n, nil
}

// object reads one direct object, or an indirect reference.
func (p *parser) object() (object, error) {
	p.skipSpace()

	if p.pos == len(p.buf) {
		return nil, p.short()
	}

	switch c := p.buf[p.pos]; {
	case c == '/':
		return p.name()
	case c == '(':
		return p.literal()
	case c == '<':
		return p.angle()
	case c == '[':
		return p.array()
	case strings.IndexByte("+-.0123456789", c) >= 0:
		return p.number()
	case isRegular(c):
		return p.word()
	default:
		return nil, malformed("unexpected %q", c)
	}
}

// angle reads a dictionary or a hexadecimal string, which both open with <.
func (p *parser) angle() (object, error) {
	if p.pos+1 == len(p.buf) {
		return nil, p.short()
	}

	if p.buf[p.pos+1] == '<' {
		return p.dict()
	}

	return p.hex()
}

func (p *parser) word() (object, error) {
	kw, err := p.keyword()
	if err != nil {
		return nil, err
	}

	switch kw {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	}

	return nil, malformed("unexpected keyword %q", kw)
}

// number reads an integer or real, and an integer followed by another and R
// as a reference.
func (p *parser) number() (object, error) {
	start := p.pos

	tok, err := p.keyword()
	if err != nil {
		return nil, err
	}

	if n, err := strconv.ParseInt(tok, 10, 64); err == nil {
		if tok[0] == '+' || tok[0] == '-' {
			return n, nil
		}

		return p.maybeRef(n)
	}

	f, err := strconv.ParseFloat(tok, 64)
	if err != nil {
		p.pos = start
		return nil, malformed("bad number %q", tok)
	}

	return f, nil
}

func (p *parser) maybeRef(num int64) (object, error) {
	save := p.pos

	gen, err := p.keyword()
	if errors.Is(err, errShort) {
		return nil, err
	}

	g, genErr := strconv.ParseUint(gen, 10, 16)

	r, err := p.keyword()
	if errors.Is(err, errShort) {
		return nil, err
	}

	if isRef := genErr == nil && r == "R" && num <= 1<<31; !isRef {
		p.pos = save
		return num, nil
	}

	return ref{int(num), int(g)}, nil
}

// name reads a §7.3.5 name. A # not followed by two hex digits stands for
// itself.
func (p *parser) name() (object, error) {
	p.pos++

	var b []byte

	for p.pos < len(p.buf) && isRegular(p.buf[p.pos]) {
		c := p.buf[p.pos]
		if c == '#' && p.pos+2 < len(p.buf) {
			if v, err := strconv.ParseUint(string(p.buf[p.pos+1:p.pos+3]), 16, 8); err == nil {
				b = append(b, byte(v))
				p.pos += 3

				continue
			}
		}

		b = append(b, c)
		p.pos++
	}

	if p.pos == len(p.buf) && !p.whole {
		return nil, errShort
	}

	return name(b), nil
}

// literal reads a §7.3.4.2 literal string.
func (p *parser) literal() (object, error) {
	p.pos++

	var b []byte

	for nest := 0; ; {
		if p.pos == len(p.buf) {
			return nil, p.short()
		}

		c := p.buf[p.pos]
		p.pos++

		switch c {
		case '(':
			nest++
		case ')':
			if nest == 0 {
				return pdfString(b), nil
			}

			nest--
		case '\\':
			var err error
			if b, err = p.escape(b); err != nil {
				return nil, err
			}

			continue
		case '\r':
			// An end of line inside a string reads as a line feed.
			p.skipLF()

			c = '\n'
		}

		b = append(b, c)
	}
}

var escapes = map[byte]byte{'n': '\n', 'r': '\r', 't': '\t', 'b': '\b', 'f': '\f', '(': '(', ')': ')', '\\': '\\'}

// escape reads the escape after a backslash. A backslash before an end of
// line drops both, up to three octal digits name a byte modulo 256, and an
// unknown escape drops the backslash.
func (p *parser) escape(b []byte) ([]byte, error) {
	if p.pos == len(p.buf) {
		return nil, p.short()
	}

	c := p.buf[p.pos]
	p.pos++

	switch {
	case c == '\r':
		p.skipLF()
		return b, nil
	case c == '\n':
		return b, nil
	case isOctal(c):
		return append(b, p.octal(c)), nil
	}

	if e, ok := escapes[c]; ok {
		return append(b, e), nil
	}

	return append(b, c), nil
}

func (p *parser) octal(c byte) byte {
	v := int(c - '0')
	for i := 0; i < 2 && p.pos < len(p.buf) && isOctal(p.buf[p.pos]); i++ {
		v = v*8 + int(p.buf[p.pos]-'0')
		p.pos++
	}

	return byte(v)
}

func isOctal(c byte) bool { return c >= '0' && c <= '7' }

// skipLF completes a CRLF.
func (p *parser) skipLF() {
	if p.pos < len(p.buf) && p.buf[p.pos] == '\n' {
		p.pos++
	}
}

// hex reads a §7.3.4.3 hexadecimal string. A final odd digit is followed by
// an implied 0.
func (p *parser) hex() (object, error) {
	p.pos++

	var digits []byte

	for {
		if p.pos == len(p.buf) {
			return nil, p.short()
		}

		c := p.buf[p.pos]
		p.pos++

		switch {
		case c == '>':
			if len(digits)%2 == 1 {
				digits = append(digits, '0')
			}

			b := make([]byte, len(digits)/2)
			for i := range b {
				v, _ := strconv.ParseUint(string(digits[2*i:2*i+2]), 16, 8)
				b[i] = byte(v)
			}

			return pdfString(b), nil
		case isSpace(c):
		case isHexDigit(c):
			digits = append(digits, c)
		default:
			return nil, malformed("bad hex string character %q", c)
		}
	}
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func (p *parser) nest() error {
	if p.depth++; p.depth > maxDepth {
		return malformed("arrays and dictionaries nested deeper than %d", maxDepth)
	}

	return nil
}

func (p *parser) array() (object, error) {
	p.pos++
	if err := p.nest(); err != nil {
		return nil, err
	}

	var a array

	for {
		p.skipSpace()

		if p.pos == len(p.buf) {
			return nil, p.short()
		}

		if p.buf[p.pos] == ']' {
			p.pos++
			p.depth--

			return a, nil
		}

		o, err := p.object()
		if err != nil {
			return nil, err
		}

		a = append(a, o)
	}
}

func (p *parser) dict() (object, error) {
	p.pos += 2
	if err := p.nest(); err != nil {
		return nil, err
	}

	d := dict{}

	for {
		p.skipSpace()

		if p.pos+1 >= len(p.buf) {
			return nil, p.short()
		}

		if p.buf[p.pos] == '>' && p.buf[p.pos+1] == '>' {
			p.pos += 2
			p.depth--

			return d, nil
		}

		key, err := p.object()
		if err != nil {
			return nil, err
		}

		k, ok := key.(name)
		if !ok {
			return nil, malformed("dictionary key is not a name: %v", key)
		}

		if d[k], err = p.object(); err != nil {
			return nil, err
		}
	}
}

// indirect reads "num gen obj", the object, and a stream's data offset if
// it is one. base is the file offset of buf[0]. A missing endobj is
// tolerated.
func (p *parser) indirect(base int64) (int, object, error) {
	n, err := p.integer()
	if err != nil {
		return 0, nil, err
	}

	if _, err := p.integer(); err != nil {
		return 0, nil, err
	}

	if err := p.expect("obj"); err != nil {
		return 0, nil, err
	}

	o, err := p.object()
	if err != nil {
		return 0, nil, err
	}

	num := int(min(max(n, -1), 1<<31))

	d, ok := o.(dict)
	if !ok {
		return num, o, nil
	}

	at, err := p.streamStart()
	if err != nil || at < 0 {
		return num, d, err
	}

	return num, &stream{dict: d, at: base + int64(at)}, nil
}

// streamStart reads the stream keyword and its end of line, returning the
// position of the data, or -1 if no stream keyword follows.
func (p *parser) streamStart() (int, error) {
	save := p.pos

	kw, err := p.keyword()
	if err != nil {
		return 0, err
	}

	if kw != "stream" {
		p.pos = save
		return -1, nil
	}

	// §7.3.8.1: the keyword is followed by CRLF or LF. A lone CR is tolerated.
	if p.pos < len(p.buf) && p.buf[p.pos] == '\r' {
		p.pos++
	}

	p.skipLF()

	return p.pos, nil
}

// appendObject serializes o. A dictionary's keys come out sorted, so the same
// dictionary always gives the same bytes.
func appendObject(b []byte, o object) []byte {
	switch o := o.(type) {
	case nil:
		return append(b, "null"...)
	case bool:
		return strconv.AppendBool(b, o)
	case int64:
		return strconv.AppendInt(b, o, 10)
	case float64:
		return strconv.AppendFloat(b, o, 'f', -1, 64)
	case name:
		return appendName(b, o)
	case pdfString:
		return appendString(b, o)
	case ref:
		return fmt.Appendf(b, "%d %d R", o.num, o.gen)
	case array:
		return appendArray(b, o)
	case dict:
		return appendDict(b, o)
	}

	return append(b, "null"...)
}

func appendArray(b []byte, a array) []byte {
	b = append(b, '[')

	for i, e := range a {
		if i > 0 {
			b = append(b, ' ')
		}

		b = appendObject(b, e)
	}

	return append(b, ']')
}

func appendDict(b []byte, d dict) []byte {
	b = append(b, "<<"...)

	for i, k := range slices.Sorted(maps.Keys(d)) {
		if i > 0 {
			b = append(b, ' ')
		}

		b = append(appendName(b, k), ' ')
		b = appendObject(b, d[k])
	}

	return append(b, ">>"...)
}

func appendName(b []byte, n name) []byte {
	b = append(b, '/')

	for i := 0; i < len(n); i++ {
		if c := n[i]; c < '!' || c > '~' || c == '#' || isDelim(c) {
			b = fmt.Appendf(b, "#%02X", c)
		} else {
			b = append(b, c)
		}
	}

	return b
}

// appendString writes printable ASCII as a literal, escaping what §7.3.4.2
// requires, and anything else in hexadecimal, which survives any byte.
func appendString(b []byte, s pdfString) []byte {
	printable := true

	for i := 0; i < len(s); i++ {
		printable = printable && s[i] >= ' ' && s[i] <= '~'
	}

	if !printable {
		return fmt.Appendf(b, "<%X>", []byte(s))
	}

	b = append(b, '(')

	for i := 0; i < len(s); i++ {
		if c := s[i]; c == '(' || c == ')' || c == '\\' {
			b = append(b, '\\')
		}

		b = append(b, s[i])
	}

	return append(b, ')')
}
