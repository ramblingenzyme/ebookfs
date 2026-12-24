package ctl_test

import (
	"io"
	"strconv"
	"strings"
	"testing"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/fs/ctl"
)

func TestLogKeepsTheLastN(t *testing.T) {
	l := ctl.NewLog(3)

	var got []string

	for i := range 5 {
		l.Append(strconv.Itoa(i), "ok")

		got = got[:0]
		for _, e := range l.Entries() {
			got = append(got, e.Action)
		}

		want := min(i+1, 3)
		if len(got) != want || got[len(got)-1] != strconv.Itoa(i) {
			t.Fatalf("after %d appends, Entries = %q, want the last %d", i+1, got, want)
		}
	}

	if got[0] != "2" {
		t.Errorf("Entries = %q, want oldest first from 2", got)
	}
}

func TestLogFileGivesAnEntryOneLine(t *testing.T) {
	l := ctl.NewLog(3)
	l.Append("add-tag \"a\nb\" 1", "error: first\nsecond")

	h, err := ctl.NewLogFile(l).Open(plan9.OREAD)
	if err != nil {
		t.Fatal(err)
	}

	got, err := io.ReadAll(io.NewSectionReader(h, 0, 1<<10))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Count(string(got), "\n") != 1 || !strings.Contains(string(got), `first\nsecond`) {
		t.Errorf("log = %q, want one line", got)
	}
}
