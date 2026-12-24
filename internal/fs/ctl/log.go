package ctl

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
)

type LogEntry struct {
	Timestamp time.Time
	Action    string // a ctl command line, an inbox ingest or a failed edit
	Result    string
}

// Log is an in-memory ring buffer of the last N entries, shared across every 9P
// connection for the server's lifetime.
type Log struct {
	mu      sync.Mutex
	entries []LogEntry
	max     int
	next    int
	full    bool
}

func NewLog(max int) *Log {
	return &Log{
		entries: make([]LogEntry, max),
		max:     max,
	}
}

func (l *Log) Append(action, result string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.entries[l.next] = LogEntry{
		Timestamp: time.Now(),
		Action:    action,
		Result:    result,
	}
	l.next = (l.next + 1) % l.max

	if l.next == 0 {
		l.full = true
	}
}

// Entries returns a copy, oldest first.
func (l *Log) Entries() []LogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()

	var out []LogEntry
	if l.full {
		out = make([]LogEntry, l.max)
		copy(out, l.entries[l.next:])
		copy(out[l.max-l.next:], l.entries[:l.next])
	} else {
		out = make([]LogEntry, l.next)
		copy(out, l.entries[:l.next])
	}

	return out
}

// NewLogFile gives each entry one line. A command, a file name or an error may
// hold a newline, which would otherwise read as a separate entry.
func NewLogFile(log *Log) *vfile.Generated {
	return vfile.NewGenerated("log", func() ([]byte, error) {
		entries := log.Entries()
		if len(entries) == 0 {
			return []byte("(nothing logged yet)\n"), nil
		}

		var buf []byte

		oneLine := strings.NewReplacer("\n", `\n`)
		for _, e := range entries {
			buf = fmt.Appendf(buf, "%s  %-30s  %s\n",
				e.Timestamp.Format("2006-01-02 15:04:05"),
				oneLine.Replace(e.Action),
				oneLine.Replace(e.Result),
			)
		}

		return buf, nil
	})
}
