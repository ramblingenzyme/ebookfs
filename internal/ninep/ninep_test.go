package ninep_test

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/wiretest"
)

// The tests work on fid 1 unless they need another.

func writeCall(data string) *plan9.Fcall {
	return &plan9.Fcall{Type: plan9.Twrite, Fid: 1, Data: []byte(data)}
}

func openCall(mode uint8) *plan9.Fcall {
	return &plan9.Fcall{Type: plan9.Topen, Fid: 1, Mode: mode}
}

func numbered(calls ...*plan9.Fcall) []*plan9.Fcall {
	for i, c := range calls {
		c.Tag = uint16(i + 1)
	}

	return calls
}

func refused(t *testing.T, w *wiretest.Conn, what string, call *plan9.Fcall) {
	t.Helper()

	if r := w.Try(call); r.Type != plan9.Rerror {
		t.Errorf("%s answered with %v", what, r)
	}
}

func TestPipelinedRequestsOnOneFidKeepTheirOrder(t *testing.T) {
	f := newFile("f", 0o644, "")
	addr, _ := serve(t, f)
	w := wiretest.Dial(t, addr)

	for range 20 {
		calls := numbered(
			wiretest.WalkCall(wiretest.RootFid, 1, "f"), openCall(plan9.OWRITE),
			writeCall("a"), writeCall("b"), writeCall("c"), writeCall("d"),
			wiretest.ClunkCall(1),
		)
		w.Send(calls...)

		for range calls {
			if r := w.Recv(); r.Type == plan9.Rerror {
				t.Fatal(r)
			}
		}

		if got := receive(t, f.committed, "the commit"); got != "abcd" {
			t.Fatalf("committed %q, want abcd", got)
		}
	}
}

func TestSlowCommit(t *testing.T) {
	slow := newSlowFile()
	addr, _ := serve(t, slow, newFile("fast", 0o644, "x"))
	w := wiretest.Dial(t, addr)

	w.Open(1, "slow", plan9.OWRITE)

	calls := numbered(wiretest.ClunkCall(1), &plan9.Fcall{Type: plan9.Tflush, Oldtag: 1})
	w.Send(calls...)
	receive(t, slow.closing, "the clunk")

	// The commit holds up neither other fids nor its own fid number.
	w.Open(1, "fast", plan9.OREAD)

	if got := w.ReadAll(1); got != "x" {
		t.Errorf("read %q during a commit", got)
	}

	// flush(5): the old reply comes before the Rflush or not at all.
	slow.release <- errors.New("disk full")

	if r := w.Recv(); r.Type != plan9.Rerror || r.Tag != 1 || r.Ename != "disk full" {
		t.Errorf("clunk answered with %v", r)
	}

	if r := w.Recv(); r.Type != plan9.Rflush || r.Tag != 2 {
		t.Errorf("flush answered with %v", r)
	}
}

func TestDisconnect(t *testing.T) {
	slow, open := newSlowFile(), newFile("open", 0o644, "")
	addr, _ := serve(t, slow, open)
	w := wiretest.Dial(t, addr)

	w.Open(1, "slow", plan9.OWRITE)
	w.WriteAll(1, "clunked")
	w.Open(2, "open", plan9.OWRITE)
	w.WriteAll(2, "half")

	w.Send(wiretest.ClunkCall(1))
	receive(t, slow.closing, "the clunk")
	w.Close()

	slow.release <- nil

	if got := receive(t, slow.committed, "the clunked file"); got != "clunked" {
		t.Errorf("committed %q", got)
	}

	receive(t, open.discarded, "the open file's discard")

	if len(open.committed) > 0 {
		t.Error("committed a file its client never closed")
	}
}

func TestVersion(t *testing.T) {
	f := newFile("f", 0o644, "")
	addr, _ := serve(t, f)
	w := wiretest.Dial(t, addr)

	version := func(v string, msize uint32) *plan9.Fcall {
		return w.RPC(&plan9.Fcall{Type: plan9.Tversion, Tag: plan9.NOTAG, Msize: msize, Version: v})
	}

	w.Open(1, "f", plan9.OWRITE)

	if r := version("9P2000.L", 8192); r.Version != "9P2000" || r.Msize != 8192 {
		t.Errorf("9P2000.L answered with %v", r)
	}

	// version(5): a Tversion starts the session over and frees every fid.
	receive(t, f.discarded, "the open file's discard")
	refused(t, w, "stat of a fid from the old session", &plan9.Fcall{Type: plan9.Tstat, Fid: wiretest.RootFid})

	for _, c := range []struct {
		version string
		msize   uint32
	}{{"9P1999", 8192}, {"9P2000", 10}} {
		if r := version(c.version, c.msize); r.Version != "unknown" {
			t.Errorf("version %s msize %d answered with %v", c.version, c.msize, r)
		}
	}

	if r := version("9P2000", 1<<31); r.Msize > 1<<20 {
		t.Errorf("agreed to messages of %d bytes", r.Msize)
	}

	if r := version("9P2000", 1<<20); r.Msize < 128<<10+plan9.IOHDRSZ {
		t.Errorf("messages of %d bytes split a 128 KiB write in two", r.Msize)
	}
}

func TestReplyFitsTheAgreedSize(t *testing.T) {
	long := strings.Repeat("é", 40<<10)
	slow := newSlowFile()
	addr, _ := serve(t, slow, newFile("f", 0o444, long))
	w := wiretest.Dial(t, addr)

	w.Open(1, "f", plan9.OREAD)

	r := w.RPC(&plan9.Fcall{Type: plan9.Tread, Fid: 1, Count: 1 << 31})
	if n := len(r.Data); n == 0 || n > 32<<10 {
		t.Errorf("read of 2 GiB returned %d bytes on a 32 KiB connection", n)
	}

	// An error can quote a client's whole write, past a 9P string's 64 KiB.
	w.Open(2, "slow", plan9.OWRITE)
	w.Send(wiretest.ClunkCall(2))
	receive(t, slow.closing, "the clunk")

	slow.release <- errors.New(long)

	if r := w.Recv(); r.Type != plan9.Rerror || !strings.HasPrefix(long, r.Ename) || r.Ename == "" {
		t.Errorf("long error arrived as %.80v", r)
	}
}

func TestMalformedMessageDropsTheConnection(t *testing.T) {
	addr, _ := serve(t)

	for name, msg := range map[string][]byte{
		"4 GiB length":   binary.LittleEndian.AppendUint32(nil, 1<<32-1),
		"zero length":    {0, 0, 0, 0},
		"no tag":         {5, 0, 0, 0, plan9.Tclunk},
		"short fid":      {8, 0, 0, 0, plan9.Tclunk, 1, 0, 1},
		"unknown type":   {7, 0, 0, 0, 99, 1, 0},
		"overlong names": {17, 0, 0, 0, plan9.Twalk, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0xff, 0xff},
	} {
		w := wiretest.Dial(t, addr)
		_, err := w.Write(msg)
		epubtest.Must(t, err)
		epubtest.Must(t, w.SetReadDeadline(time.Now().Add(5*time.Second)))

		if r, err := plan9.ReadFcall(w); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("%s: got %v, %v, want a closed connection", name, r, err)
		}
	}

	// Other clients are unaffected.
	wiretest.Dial(t, addr)
}

func TestWalk(t *testing.T) {
	addr, _ := serve(t, newDir("d", newFile("f", 0o444, "")), newFile("g", 0o444, ""))
	w := wiretest.Dial(t, addr)

	// walk(5): a walk that fails partway returns the qids it reached and does
	// not make newfid.
	if r := w.RPC(wiretest.WalkCall(wiretest.RootFid, 1, "d/missing")); len(r.Wqid) != 1 {
		t.Errorf("walk that stopped at its second name returned %v", r)
	}

	refused(t, w, "stat after a partial walk", &plan9.Fcall{Type: plan9.Tstat, Fid: 1})
	refused(t, w, "walk to a missing name", wiretest.WalkCall(wiretest.RootFid, 1, "missing"))

	w.Walk(wiretest.RootFid, 1, "d/f")
	refused(t, w, "walk out of a file", wiretest.WalkCall(1, 2, ".."))
	refused(t, w, "walk onto a fid in use", wiretest.WalkCall(wiretest.RootFid, 1, "g"))
	refused(t, w, "attach onto a fid in use", &plan9.Fcall{Type: plan9.Tattach, Fid: 1, Afid: plan9.NOFID})
	refused(t, w, "clunk of an unknown fid", wiretest.ClunkCall(9))

	w.Walk(1, 1, "")
	w.RPC(openCall(plan9.OREAD))
	refused(t, w, "walk from an open fid", wiretest.WalkCall(1, 2, ""))
	refused(t, w, "second open of a fid", openCall(plan9.OREAD))
}

func TestOpenModes(t *testing.T) {
	addr, _ := serve(t, newDir("d"), newFile("ro", 0o444, "x"), newFile("rw", 0o644, "x"))
	w := wiretest.Dial(t, addr)

	for _, c := range []struct {
		name string
		mode uint8
	}{
		{"d", plan9.OWRITE},
		{"d", plan9.ORDWR},
		{"d", plan9.OTRUNC},
		{"d", plan9.ORCLOSE},
		{"ro", plan9.OWRITE},
		{"ro", plan9.ORDWR},
		{"ro", plan9.OTRUNC},
		{"rw", plan9.ORCLOSE},
	} {
		w.Walk(wiretest.RootFid, 1, c.name)
		refused(t, w, c.name+" opened", openCall(c.mode))
		w.RPC(wiretest.ClunkCall(1))
	}

	read := &plan9.Fcall{Type: plan9.Tread, Fid: 1, Count: 10}

	w.Walk(wiretest.RootFid, 1, "rw")
	refused(t, w, "read before open", read)
	refused(t, w, "write before open", writeCall("x"))
	w.RPC(openCall(plan9.OREAD | plan9.OTRUNC))
	refused(t, w, "write to a fid open for reading", writeCall("x"))
	w.RPC(wiretest.ClunkCall(1))

	w.Open(1, "rw", plan9.OWRITE)
	refused(t, w, "read from a fid open for writing", read)

	// remove(5): the fid is clunked even when the remove fails.
	refused(t, w, "remove", &plan9.Fcall{Type: plan9.Tremove, Fid: 1})
	refused(t, w, "clunk after a remove", wiretest.ClunkCall(1))

	w.Walk(wiretest.RootFid, 1, "d")
	refused(t, w, "create", &plan9.Fcall{Type: plan9.Tcreate, Fid: 1, Name: "new", Perm: 0o644, Mode: plan9.OWRITE})
}

func TestReadDirectory(t *testing.T) {
	addr, _ := serve(t, newFile("a", 0o444, ""), newFile("bb", 0o444, ""), newFile("ccc", 0o444, ""), deleted{},
		newFile(strings.Repeat("x", 70<<10), 0o444, ""))
	w := wiretest.Dial(t, addr)
	w.Open(1, "", plan9.OREAD)

	read := func(offset uint64, count uint32) *plan9.Fcall {
		return w.Try(&plan9.Fcall{Type: plan9.Tread, Fid: 1, Offset: offset, Count: count})
	}

	all := read(0, 8192).Data
	size := uint64(binary.LittleEndian.Uint16(all)) + 2 // the first entry's

	// The name too long to encode is dropped without losing the others.
	if n := uint64(len(all)); n != 3*size+3 {
		t.Fatalf("listing is %d bytes, want three entries", n)
	}

	// read(5): whole entries only.
	if got := read(size, uint32(size)+2).Data; string(got) != string(all[size:2*size+1]) {
		t.Errorf("read of one entry returned %d bytes", len(got))
	}

	if r := read(uint64(len(all)), 8192); r.Type != plan9.Rread || len(r.Data) != 0 {
		t.Errorf("read at the end answered with %v", r)
	}

	for _, r := range []*plan9.Fcall{read(1, 8192), read(0, 10)} {
		if r.Type != plan9.Rerror {
			t.Errorf("read that splits an entry answered with %v", r)
		}
	}
}

func TestShutdown(t *testing.T) {
	t.Run("answers what it received", func(t *testing.T) {
		slow, open := newSlowFile(), newFile("open", 0o644, "")
		addr, stop := serve(t, slow, open)
		w := wiretest.Dial(t, addr)

		w.Open(1, "slow", plan9.OWRITE)
		w.Open(2, "open", plan9.OWRITE)
		w.Send(wiretest.ClunkCall(1))
		receive(t, slow.closing, "the clunk")

		time.AfterFunc(20*time.Millisecond, func() { slow.release <- nil })
		stop()

		if r := w.Recv(); r.Type != plan9.Rclunk {
			t.Errorf("clunk answered with %v", r)
		}

		if _, err := plan9.ReadFcall(w); !errors.Is(err, io.EOF) {
			t.Errorf("connection after shutdown: %v, want EOF", err)
		}

		receive(t, open.discarded, "the open file's discard")
	})

	t.Run("gives up at the deadline", func(t *testing.T) {
		slow := newSlowFile()
		l, err := net.Listen("tcp", "127.0.0.1:0")
		epubtest.Must(t, err)

		srv := ninep.NewServer(newDir("/", slow))

		go func() { _ = srv.Serve(l) }()

		w := wiretest.Dial(t, l.Addr().String())
		w.Open(1, "slow", plan9.OWRITE)
		w.Send(wiretest.ClunkCall(1))
		receive(t, slow.closing, "the clunk")

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()

		if err := srv.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("shutdown with a stuck commit: %v", err)
		}

		slow.release <- nil
	})

	t.Run("before serve", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		epubtest.Must(t, err)

		srv := ninep.NewServer(newDir("/"))
		epubtest.Must(t, srv.Shutdown(context.Background()))
		epubtest.Must(t, srv.Serve(l))
	})
}
