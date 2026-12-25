package ninep_test

import (
	"context"
	"errors"
	"hash/fnv"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

type node struct {
	name string
	mode plan9.Perm
}

func (n node) Stat() (plan9.Dir, error) {
	h := fnv.New64a()
	h.Write([]byte(n.name))

	return plan9.Dir{Name: n.name, Mode: n.mode, Qid: plan9.Qid{Path: h.Sum64()}}, nil
}

// deleted is a node that went after its directory listed it.
type deleted struct{}

func (deleted) Stat() (plan9.Dir, error) { return plan9.Dir{}, os.ErrNotExist }

type dir struct {
	node
	children []ninep.Node
}

func newDir(name string, children ...ninep.Node) *dir {
	return &dir{node{name, plan9.DMDIR | 0o555}, children}
}

func (d *dir) List() ([]ninep.Node, error) { return d.children, nil }

func (d *dir) Walk(name string) (ninep.Node, error) {
	for _, c := range d.children {
		if s, _ := c.Stat(); s.Name == name {
			return c, nil
		}
	}

	return nil, errors.New("file does not exist")
}

// file reports what becomes of each open on its channels.
type file struct {
	node
	content   string
	committed chan string
	discarded chan struct{}
	closing   chan struct{} // receives when Close is called, if not nil
	release   chan error    // Close returns what it receives, if not nil
}

func newFile(name string, mode plan9.Perm, content string) *file {
	return &file{
		node: node{name, mode}, content: content,
		committed: make(chan string, 10), discarded: make(chan struct{}, 10),
	}
}

// newSlowFile is named "slow". Its Close blocks until the test sends it a result.
func newSlowFile() *file {
	f := newFile("slow", 0o644, "")
	f.closing, f.release = make(chan struct{}, 10), make(chan error)

	return f
}

func (f *file) Open(uint8) (ninep.Handle, error) { return &handle{file: f}, nil }

type handle struct {
	file    *file
	written []byte
}

func (h *handle) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(h.file.content)) {
		return 0, io.EOF
	}

	return copy(p, h.file.content[off:]), nil
}

// WriteAt appends, so writes that run out of order show in the result. The
// first is the slowest, to let a later one overtake it.
func (h *handle) WriteAt(p []byte, _ int64) (int, error) {
	if len(h.written) == 0 {
		time.Sleep(5 * time.Millisecond)
	}

	h.written = append(h.written, p...)

	return len(p), nil
}

func (h *handle) Close() error {
	if h.file.release != nil {
		h.file.closing <- struct{}{}

		if err := <-h.file.release; err != nil {
			return err
		}
	}

	h.file.committed <- string(h.written)

	return nil
}

func (h *handle) Discard() { h.file.discarded <- struct{}{} }

// serve returns stop, which shuts the server down and fails the test unless
// that and Serve both return cleanly. It also runs when the test ends.
func serve(t *testing.T, children ...ninep.Node) (addr string, stop func()) {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	epubtest.Must(t, err)

	srv := ninep.NewServer(newDir("/", children...))
	served := make(chan error, 1)

	go func() { served <- srv.Serve(l) }()

	stopped := false
	stop = func() {
		if stopped {
			return
		}

		stopped = true

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			t.Error("shutdown:", err)
		}

		if err := <-served; err != nil {
			t.Error("serve:", err)
		}
	}
	t.Cleanup(stop)

	return l.Addr().String(), stop
}

func receive[T any](t *testing.T, ch <-chan T, what string) (v T) {
	t.Helper()

	select {
	case v = <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for", what)
	}

	return v
}
