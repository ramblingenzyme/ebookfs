// Package wiretest drives a 9P server one message at a time.
package wiretest

import (
	"net"
	"strings"
	"testing"
	"time"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

// RootFid is the fid Dial attaches. Tests number their own from 1.
const RootFid = 0

// Conn is a 9P connection driven one message at a time. client.Conn picks its
// own fids and tags and waits for each reply, so it cannot pipeline.
type Conn struct {
	t *testing.T
	net.Conn
}

func Dial(t *testing.T, addr string) *Conn {
	t.Helper()

	conn, err := net.Dial("tcp", addr)
	epubtest.Must(t, err)
	t.Cleanup(func() { conn.Close() })

	w := &Conn{t, conn}
	w.RPC(&plan9.Fcall{Type: plan9.Tversion, Tag: plan9.NOTAG, Msize: 32 << 10, Version: plan9.VERSION9P})
	w.RPC(&plan9.Fcall{Type: plan9.Tattach, Fid: RootFid, Afid: plan9.NOFID, Uname: "glenda"})

	return w
}

// Send puts every message in one write, so the server has them all before it
// answers any.
func (w *Conn) Send(calls ...*plan9.Fcall) {
	w.t.Helper()

	var out []byte

	for _, c := range calls {
		b, err := c.Bytes()
		epubtest.Must(w.t, err)

		out = append(out, b...)
	}

	_, err := w.Write(out)
	epubtest.Must(w.t, err)
}

func (w *Conn) Recv() *plan9.Fcall {
	w.t.Helper()
	epubtest.Must(w.t, w.SetReadDeadline(time.Now().Add(10*time.Second)))

	reply, err := plan9.ReadFcall(w)
	epubtest.Must(w.t, err)

	return reply
}

// Try returns the reply to call, which may be an Rerror.
func (w *Conn) Try(call *plan9.Fcall) *plan9.Fcall {
	w.t.Helper()
	w.Send(call)

	reply := w.Recv()
	if reply.Tag != call.Tag || reply.Type != call.Type+1 && reply.Type != plan9.Rerror {
		w.t.Fatalf("%v answered with %v", call, reply)
	}

	return reply
}

func (w *Conn) RPC(call *plan9.Fcall) *plan9.Fcall {
	w.t.Helper()

	reply := w.Try(call)
	if reply.Type == plan9.Rerror {
		w.t.Fatalf("%v: %s", call, reply.Ename)
	}

	return reply
}

// Walk returns the qid it arrives at. An empty name clones fid.
func (w *Conn) Walk(fid, newfid uint32, name string) (last plan9.Qid) {
	w.t.Helper()

	call := WalkCall(fid, newfid, name)

	qids := w.RPC(call).Wqid
	if len(qids) != len(call.Wname) {
		w.t.Fatalf("walk %q stopped after %d names", name, len(qids))
	}

	if len(qids) > 0 {
		last = qids[len(qids)-1]
	}

	return last
}

func WalkCall(fid, newfid uint32, name string) *plan9.Fcall {
	names := strings.FieldsFunc(name, func(r rune) bool { return r == '/' })

	return &plan9.Fcall{Type: plan9.Twalk, Fid: fid, Newfid: newfid, Wname: names}
}

func (w *Conn) Open(fid uint32, name string, mode uint8) {
	w.t.Helper()
	w.Walk(RootFid, fid, name)
	w.RPC(&plan9.Fcall{Type: plan9.Topen, Fid: fid, Mode: mode})
}

func (w *Conn) ReadAll(fid uint32) string {
	w.t.Helper()

	var data []byte

	for {
		chunk := w.RPC(&plan9.Fcall{Type: plan9.Tread, Fid: fid, Offset: uint64(len(data)), Count: 16 << 10}).Data
		if len(chunk) == 0 {
			return string(data)
		}

		data = append(data, chunk...)
	}
}

func (w *Conn) WriteAll(fid uint32, data string) {
	w.t.Helper()

	for off := 0; off < len(data); {
		chunk := data[off:min(off+16<<10, len(data))]
		off += int(w.RPC(&plan9.Fcall{Type: plan9.Twrite, Fid: fid, Offset: uint64(off), Data: []byte(chunk)}).Count)
	}
}

func ClunkCall(fid uint32) *plan9.Fcall {
	return &plan9.Fcall{Type: plan9.Tclunk, Fid: fid}
}

func (w *Conn) Stat(fid uint32) *plan9.Dir {
	w.t.Helper()

	d, err := plan9.UnmarshalDir(w.RPC(&plan9.Fcall{Type: plan9.Tstat, Fid: fid}).Stat)
	epubtest.Must(w.t, err)

	return d
}

// WstatCall changes only the fields set assigns, since stat(5) reads the
// values Null leaves as "don't touch".
func WstatCall(t *testing.T, fid uint32, set func(*plan9.Dir)) *plan9.Fcall {
	t.Helper()

	var d plan9.Dir

	d.Null()
	set(&d)

	b, err := d.Bytes()
	epubtest.Must(t, err)

	return &plan9.Fcall{Type: plan9.Twstat, Fid: fid, Stat: b}
}
