package ninep

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"

	"9fans.net/go/plan9"
)

// dirHandle reads a directory as the stats of its nodes.
type dirHandle struct {
	dir     Dir
	entries [][]byte // encoded by the last read at offset 0
}

// ReadAt returns whole entries. It takes any offset an entry starts at, since
// seekdir(3) returns to one an earlier read reported.
func (h *dirHandle) ReadAt(p []byte, off int64) (int, error) {
	if off == 0 {
		if err := h.list(); err != nil {
			return 0, err
		}
	}

	rest := h.entries
	for ; off > 0 && len(rest) > 0; rest = rest[1:] {
		size := int64(len(rest[0]))
		if off < size {
			return 0, errors.New("directory offset is inside an entry")
		}

		off -= size
	}

	if len(rest) == 0 {
		return 0, io.EOF
	}

	if len(rest[0]) > len(p) {
		return 0, errors.New("read count is less than one directory entry")
	}

	n := 0
	for ; len(rest) > 0 && len(rest[0]) <= len(p)-n; rest = rest[1:] {
		n += copy(p[n:], rest[0])
	}

	return n, nil
}

func (h *dirHandle) list() error {
	nodes, err := h.dir.List()
	if err != nil {
		return err
	}

	h.entries = make([][]byte, 0, len(nodes))

	for _, n := range nodes {
		e, err := encodeStat(n)
		if errors.Is(err, os.ErrNotExist) {
			continue // it went after List returned
		}

		if err != nil {
			slog.Error("9P entry left out of its listing", "error", err)
			continue
		}

		h.entries = append(h.entries, e)
	}

	return nil
}

func (*dirHandle) WriteAt([]byte, int64) (int, error) { return 0, errIsDir }

func (*dirHandle) Close() error { return nil }

func (*dirHandle) Discard() {}

// statFixedSize is a stat's encoded size less the contents of its strings.
const statFixedSize = 49

// encodeStat refuses names too long for the 16-bit length a stat is sent with,
// since Dir.Bytes panics on them.
func encodeStat(n Node) ([]byte, error) {
	d, err := stat(n)
	if err != nil {
		return nil, err
	}

	if len(d.Name)+len(d.Uid)+len(d.Gid)+len(d.Muid) > math.MaxUint16-statFixedSize {
		return nil, fmt.Errorf("name of %d bytes is too long to send", len(d.Name))
	}

	return d.Bytes()
}

func stat(n Node) (plan9.Dir, error) {
	d, err := n.Stat()
	d.Qid.Type = uint8(d.Mode >> 24)

	return d, err
}
