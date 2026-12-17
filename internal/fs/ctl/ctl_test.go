package ctl_test

import (
	"strconv"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/fs/ctl"
)

func TestCommandLogKeepsTheLastN(t *testing.T) {
	l := ctl.NewCommandLog(3)

	var got []string

	for i := range 5 {
		l.Append(strconv.Itoa(i), "ok")

		got = got[:0]
		for _, e := range l.Entries() {
			got = append(got, e.Command)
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
