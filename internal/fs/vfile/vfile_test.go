package vfile_test

import (
	"bytes"
	"errors"
	"testing"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
)

type write struct {
	off  int64
	data string
}

func TestEdit(t *testing.T) {
	const untouched = "nothing committed"

	for _, c := range []struct {
		name, seed string
		writes     []write
		want       string
		fails      bool
	}{
		{"nothing written", "old", nil, untouched, false},
		{"an empty write", "old", []write{{0, ""}}, untouched, false},
		{"no seed", "", []write{{0, "hel"}, {3, "lo"}}, "hello", false},
		{"append", "old", []write{{3, "er"}}, "older", false},
		{"in the middle", "original", []write{{2, "XY"}}, "orXYinal", false},
		{"shorter from the start", "original", []write{{0, "new"}}, "new", false},
		{"shorter from the start in two", "original", []write{{0, "ne"}, {2, "w"}}, "new", false},
		{"past a gap", "", []write{{2, "x"}}, "\x00\x00x", false},
		{"exactly the maximum", "", []write{{0, "0123456789"}}, "0123456789", false},
		// Committing would keep the part that fit.
		{"past the maximum", "", []write{{0, "012345678"}, {9, "9a"}}, untouched, true},
		{"offset past the maximum", "", []write{{11, "x"}}, untouched, true},
		{"offset that would wrap", "", []write{{1<<63 - 1, "x"}}, untouched, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := untouched
			e := &vfile.Edit{Seed: []byte(c.seed), Max: 10, Commit: func(data []byte) error {
				got = string(data)
				return nil
			}}

			for _, w := range c.writes {
				_, _ = e.WriteAt([]byte(w.data), w.off)
			}

			if err := e.Close(); (err != nil) != c.fails || got != c.want {
				t.Errorf("committed %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

// Content and Seed can share an array.
func TestEditLeavesItsContentAlone(t *testing.T) {
	old := []byte("old")
	e := &vfile.Edit{Content: old, Seed: old, Max: 10, Commit: func([]byte) error { return nil }}

	if _, err := e.WriteAt([]byte("new"), 0); err != nil {
		t.Fatal(err)
	}

	p := make([]byte, 3)
	if _, err := e.ReadAt(p, 0); err != nil || string(p) != "old" {
		t.Errorf("read %q, %v after a write", p, err)
	}
}

func TestCommand(t *testing.T) {
	var ran []string

	c := vfile.NewCommand("/ctl", func() string { return "hint" }, func(line string) error {
		ran = append(ran, line)
		return nil
	})

	for _, s := range []string{" \n", " add-tag x 1\n"} {
		h, err := c.Open(plan9.ORDWR)
		if err != nil {
			t.Fatal(err)
		}

		p := make([]byte, 4)
		if _, err := h.ReadAt(p, 0); err != nil || string(p) != "hint" {
			t.Errorf("read %q, %v", p, err)
		}

		_, _ = h.WriteAt([]byte(s), 0)

		if err := h.Close(); err != nil {
			t.Fatal(err)
		}
	}

	if len(ran) != 1 || ran[0] != "add-tag x 1" {
		t.Errorf("ran %q", ran)
	}
}

// The first write lands where a mount's >> puts it, at the length of an earlier
// command.
func TestCommandIgnoresOffsets(t *testing.T) {
	var ran string

	c := vfile.NewCommand("/ctl", func() string { return "" }, func(line string) error {
		ran = line
		return nil
	})

	h, err := c.Open(plan9.OWRITE)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = h.WriteAt([]byte("add-tag "), 14)
	_, _ = h.WriteAt([]byte("sf 1\n"), 22)

	if err := h.Close(); err != nil || ran != "add-tag sf 1" {
		t.Errorf("ran %q: %v", ran, err)
	}
}

type closeSpy struct {
	*bytes.Reader
	closed int
}

func (r *closeSpy) Close() error {
	r.closed++
	return nil
}

func TestReadOnlyClosesItsReader(t *testing.T) {
	r := &closeSpy{}
	vfile.ReadOnly(r).Discard()

	if err := vfile.ReadOnly(r).Close(); err != nil || r.closed != 2 {
		t.Errorf("closed %d times, %v; want once by Discard and once by Close", r.closed, err)
	}
}

func TestGeneratedFailsToOpenWithItsLoad(t *testing.T) {
	errLoad := errors.New("load failed")
	g := vfile.NewGenerated("stats", func() ([]byte, error) { return nil, errLoad })

	if _, err := g.Open(0); !errors.Is(err, errLoad) {
		t.Errorf("open: %v, want the load's error", err)
	}

	if d, err := g.Stat(); err != nil || d.Name != "stats" {
		t.Errorf("stat %v, %v; want it still listed", d, err)
	}
}
