package ninep

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"9fans.net/go/plan9"
)

const (
	// maxMsize fits a write of 128 KiB, the block size of cp and cat. A round
	// 128 KiB would leave no room for the header and split each one in two.
	maxMsize = 128<<10 + plan9.IOHDRSZ
	// minMsize fits any Rerror and the Rstat of a file with ordinary names.
	minMsize = 1024
	// maxEname keeps an error that quotes the client's own megabyte of input
	// inside one message. 9P strings also carry a 16-bit length.
	maxEname = 512
	// maxRequests bounds the goroutines one connection can hold.
	maxRequests = 64
	// drainTimeout bounds the wait on a client that stopped reading replies.
	drainTimeout = 5 * time.Second
)

// conn serves one client. The goroutine in serve reads requests and is the only
// one to touch fids, so a request sees the fid table as every request sent
// before it left it. A client may reuse a fid number as soon as it has sent the
// Tclunk. File work runs on other goroutines, in arrival order within a fid.
type conn struct {
	net.Conn
	in    *bufio.Reader
	root  Dir
	msize uint32
	fids  map[uint32]*fid

	running sync.WaitGroup
	slots   chan struct{}

	mu       sync.Mutex // guards what follows, and writes to Conn
	inFlight map[uint16]chan struct{}
}

func newConn(nc net.Conn, root Dir) *conn {
	return &conn{
		Conn:     nc,
		in:       bufio.NewReader(nc),
		root:     root,
		msize:    maxMsize,
		fids:     make(map[uint32]*fid),
		slots:    make(chan struct{}, maxRequests),
		inFlight: make(map[uint16]chan struct{}),
	}
}

func (c *conn) serve() {
	defer c.Close()

	for {
		t, err := c.receive()
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, os.ErrDeadlineExceeded) {
				slog.Warn("9P connection dropped", "remote", c.RemoteAddr().String(), "error", err)
			}

			break
		}

		c.dispatch(t)
	}

	_ = c.SetWriteDeadline(time.Now().Add(drainTimeout))
	c.reset()
}

// receive checks the length itself, since plan9.ReadFcall allocates whatever a
// client claims, up to 4 GiB.
func (c *conn) receive() (*plan9.Fcall, error) {
	var head [4]byte
	if _, err := io.ReadFull(c.in, head[:]); err != nil {
		return nil, err
	}

	size := binary.LittleEndian.Uint32(head[:])
	if size < uint32(len(head)) || size > c.msize {
		return nil, fmt.Errorf("message of %d bytes, limit %d", size, c.msize)
	}

	msg := make([]byte, size)
	copy(msg, head[:])

	if _, err := io.ReadFull(c.in, msg[len(head):]); err != nil {
		return nil, err
	}

	return plan9.UnmarshalFcall(msg)
}

func (c *conn) dispatch(t *plan9.Fcall) {
	switch t.Type {
	case plan9.Tversion:
		c.reply(t, c.version(t), nil)
	case plan9.Tauth:
		c.reply(t, nil, errors.New("authentication not required"))
	case plan9.Tattach:
		r, err := c.attach(t)
		c.reply(t, r, err)
	case plan9.Twalk:
		r, err := c.walk(t)
		c.reply(t, r, err)
	case plan9.Tflush:
		c.flush(t)
	default:
		c.dispatchFid(t)
	}
}

func (c *conn) dispatchFid(t *plan9.Fcall) {
	run, ok := fidRequests[t.Type]
	if !ok {
		c.reply(t, nil, errors.New("not a request"))
		return
	}

	f, ok := c.fids[t.Fid]
	if !ok {
		c.reply(t, nil, errUnknownFid)
		return
	}

	if t.Type == plan9.Tclunk || t.Type == plan9.Tremove {
		delete(c.fids, t.Fid)
	}

	// Set here because a later Tversion may change it.
	t.Count = min(t.Count, c.msize-plan9.IOHDRSZ)

	previous := f.last
	f.last = c.start(t, func() (*plan9.Fcall, error) {
		<-previous
		return run(f, t)
	})
}

// start answers t from another goroutine and returns a channel that closes once
// the reply is written.
func (c *conn) start(t *plan9.Fcall, run func() (*plan9.Fcall, error)) chan struct{} {
	done := make(chan struct{})

	c.slots <- struct{}{}

	c.mu.Lock()
	c.inFlight[t.Tag] = done
	c.mu.Unlock()

	c.running.Go(func() {
		r, err := run()
		c.reply(t, r, err)

		c.mu.Lock()
		// The client may already have reused the tag.
		if c.inFlight[t.Tag] == done {
			delete(c.inFlight, t.Tag)
		}
		c.mu.Unlock()

		close(done)
		<-c.slots
	})

	return done
}

// flush never interrupts the old request. flush(5) allows its reply before the
// Rflush but not after, so the Rflush waits for it.
func (c *conn) flush(t *plan9.Fcall) {
	c.mu.Lock()
	old := c.inFlight[t.Oldtag]
	c.mu.Unlock()

	c.start(t, func() (*plan9.Fcall, error) {
		if old != nil {
			<-old
		}

		return &plan9.Fcall{}, nil
	})
}

func (c *conn) reply(t, r *plan9.Fcall, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, err := c.Write(encodeReply(t, r, err)); err != nil {
		// Part of the message may be out, which nothing sent later can mend.
		c.Close()
	}
}

func encodeReply(t, r *plan9.Fcall, err error) []byte {
	if err == nil {
		r.Type, r.Tag = t.Type+1, t.Tag

		var msg []byte
		if msg, err = r.Bytes(); err == nil {
			return msg
		}
	}

	ename := err.Error()
	if len(ename) > maxEname {
		ename = strings.ToValidUTF8(ename[:maxEname], "")
	}

	// Bytes fails only on an unknown type or too many walk names.
	msg, _ := (&plan9.Fcall{Type: plan9.Rerror, Tag: t.Tag, Ename: ename}).Bytes()

	return msg
}

// reset waits for every request to be answered, then drops every fid.
func (c *conn) reset() {
	c.running.Wait()

	for _, f := range c.fids {
		f.discard()
	}

	clear(c.fids)
}

func (c *conn) version(t *plan9.Fcall) *plan9.Fcall {
	c.reset()

	// version(5) ignores what follows the period, so 9P2000.L gets 9P2000.
	if v, _, _ := strings.Cut(t.Version, "."); v != plan9.VERSION9P || t.Msize < minMsize {
		return &plan9.Fcall{Msize: t.Msize, Version: "unknown"}
	}

	c.msize = min(t.Msize, maxMsize)

	return &plan9.Fcall{Msize: c.msize, Version: plan9.VERSION9P}
}

func (c *conn) attach(t *plan9.Fcall) (*plan9.Fcall, error) {
	if _, ok := c.fids[t.Fid]; ok {
		return nil, errFidInUse
	}

	d, err := stat(c.root)
	if err != nil {
		return nil, err
	}

	c.fids[t.Fid] = newFid([]Node{c.root})

	return &plan9.Fcall{Qid: d.Qid}, nil
}

func (c *conn) walk(t *plan9.Fcall) (*plan9.Fcall, error) {
	from, ok := c.fids[t.Fid]
	if !ok {
		return nil, errUnknownFid
	}

	if _, ok := c.fids[t.Newfid]; ok && t.Newfid != t.Fid {
		return nil, errFidInUse
	}

	// Its last request may be a Tcreate, which moves it.
	<-from.last

	if from.opened() {
		return nil, errors.New("fid is open")
	}

	path, qids, err := walkPath(from.path, t.Wname)
	if err != nil && len(qids) == 0 {
		return nil, err
	}

	// A walk that stops partway reports how far it got and makes no fid.
	if err == nil {
		c.fids[t.Newfid] = newFid(path)
	}

	return &plan9.Fcall{Wqid: qids}, nil
}
