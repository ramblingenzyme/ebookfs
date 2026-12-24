package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

// The section numbers here are the Plan 9 manual's: walk(5), flush(5), stat(5).

// rootFid is the fid dialWire attaches. Tests number their own from 1.
const rootFid = 0

// wire is a 9P connection driven one message at a time. client.Conn picks its
// own fids and tags and waits for each reply, so it cannot pipeline.
type wire struct {
	t *testing.T
	net.Conn
}

func dialWire(t *testing.T, addr string) *wire {
	t.Helper()

	conn, err := net.Dial("tcp", addr)
	epubtest.Must(t, err)
	t.Cleanup(func() { conn.Close() })

	w := &wire{t, conn}
	w.rpc(&plan9.Fcall{Type: plan9.Tversion, Tag: plan9.NOTAG, Msize: 32 << 10, Version: plan9.VERSION9P})
	w.rpc(&plan9.Fcall{Type: plan9.Tattach, Fid: rootFid, Afid: plan9.NOFID, Uname: "glenda"})

	return w
}

// send puts every message in one write, so the server has them all before it
// answers any.
func (w *wire) send(calls ...*plan9.Fcall) {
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

func (w *wire) recv() *plan9.Fcall {
	w.t.Helper()
	epubtest.Must(w.t, w.SetReadDeadline(time.Now().Add(10*time.Second)))

	reply, err := plan9.ReadFcall(w)
	epubtest.Must(w.t, err)

	return reply
}

// try returns the reply to call, which may be an Rerror.
func (w *wire) try(call *plan9.Fcall) *plan9.Fcall {
	w.t.Helper()
	w.send(call)

	reply := w.recv()
	if reply.Tag != call.Tag || reply.Type != call.Type+1 && reply.Type != plan9.Rerror {
		w.t.Fatalf("%v answered with %v", call, reply)
	}

	return reply
}

func (w *wire) rpc(call *plan9.Fcall) *plan9.Fcall {
	w.t.Helper()

	reply := w.try(call)
	if reply.Type == plan9.Rerror {
		w.t.Fatalf("%v: %s", call, reply.Ename)
	}

	return reply
}

// walk returns the qid it arrives at. An empty name clones fid.
func (w *wire) walk(fid, newfid uint32, name string) (last plan9.Qid) {
	w.t.Helper()

	call := walkCall(fid, newfid, name)

	qids := w.rpc(call).Wqid
	if len(qids) != len(call.Wname) {
		w.t.Fatalf("walk %q stopped after %d names", name, len(qids))
	}

	if len(qids) > 0 {
		last = qids[len(qids)-1]
	}

	return last
}

func walkCall(fid, newfid uint32, name string) *plan9.Fcall {
	names := strings.FieldsFunc(name, func(r rune) bool { return r == '/' })

	return &plan9.Fcall{Type: plan9.Twalk, Fid: fid, Newfid: newfid, Wname: names}
}

func (w *wire) open(fid uint32, name string, mode uint8) {
	w.t.Helper()
	w.walk(rootFid, fid, name)
	w.rpc(&plan9.Fcall{Type: plan9.Topen, Fid: fid, Mode: mode})
}

func (w *wire) readAll(fid uint32) string {
	w.t.Helper()

	var data []byte

	for {
		chunk := w.rpc(&plan9.Fcall{Type: plan9.Tread, Fid: fid, Offset: uint64(len(data)), Count: 16 << 10}).Data
		if len(chunk) == 0 {
			return string(data)
		}

		data = append(data, chunk...)
	}
}

func (w *wire) write(fid uint32, data string) {
	w.t.Helper()

	for off := 0; off < len(data); {
		chunk := data[off:min(off+16<<10, len(data))]
		off += int(w.rpc(&plan9.Fcall{Type: plan9.Twrite, Fid: fid, Offset: uint64(off), Data: []byte(chunk)}).Count)
	}
}

// upload leaves fid open on a new inbox file holding data.
func (w *wire) upload(fid uint32, name, data string) {
	w.t.Helper()
	w.walk(rootFid, fid, "inbox")
	w.rpc(&plan9.Fcall{Type: plan9.Tcreate, Fid: fid, Name: name, Perm: 0o644, Mode: plan9.OWRITE})
	w.write(fid, data)
}

func clunkCall(fid uint32) *plan9.Fcall {
	return &plan9.Fcall{Type: plan9.Tclunk, Fid: fid}
}

func (w *wire) stat(fid uint32) *plan9.Dir {
	w.t.Helper()

	d, err := plan9.UnmarshalDir(w.rpc(&plan9.Fcall{Type: plan9.Tstat, Fid: fid}).Stat)
	epubtest.Must(w.t, err)

	return d
}

// wstatCall changes only the fields set assigns, since stat(5) reads the
// values Null leaves as "don't touch".
func wstatCall(t *testing.T, fid uint32, set func(*plan9.Dir)) *plan9.Fcall {
	t.Helper()

	var d plan9.Dir

	d.Null()
	set(&d)

	b, err := d.Bytes()
	epubtest.Must(t, err)

	return &plan9.Fcall{Type: plan9.Twstat, Fid: fid, Stat: b}
}

// serveBooks serves a library of the given package documents, numbered from
// id 1, until the test ends.
func serveBooks(t *testing.T, opfs ...string) (p9 ninePClient, addr, root string) {
	t.Helper()

	cfg, root, addr, _ := serveConfig(t)

	// Not a defer in the caller: connections close in later cleanups, which
	// run first, and Shutdown waits for every connection.
	p9, stop := start(t, cfg, addr)
	t.Cleanup(stop)

	for _, opf := range opfs {
		epubtest.Must(t, p9.write("/inbox/new.epub", string(epubtest.Bytes(opf, nil)), true, true))
	}

	return p9, addr, root
}

func TestWireDotDot(t *testing.T) {
	p9, addr, _ := serveBooks(t, epubtest.Simple("Dune", "Frank Herbert"))

	for field, value := range map[string]string{"series": "Saga", "tags": "t1", "subjects": "s1"} {
		epubtest.Must(t, p9.write("/books/Dune/"+field, value, false, true))
	}

	handle := "/search/" + p9.clone()
	epubtest.Must(t, p9.write(handle+"/ctl", "title:Dune", false, true))

	t.Run("from a listing", func(t *testing.T) {
		w := dialWire(t, addr)
		// walk(5): ".." in the root is the root.
		root := w.walk(rootFid, 1, "books/..")
		if again := w.walk(rootFid, 2, ".."); again != root {
			t.Errorf(".. from the root reached %v, want %v", again, root)
		}

		if got, want := w.walk(rootFid, 3, "by-tag/t1/.."), w.walk(rootFid, 4, "by-tag"); got != want {
			t.Errorf(".. from by-tag/t1 reached %v, want %v", got, want)
		}
	})

	t.Run("from a book", func(t *testing.T) {
		t.Skip("go9p gives a book one parent, the listing it was last added to; unskip with the 9P server rewrite (ptah t5nv)")

		w := dialWire(t, addr)
		listings := []string{
			"/books", "/by-author/Frank Herbert", "/by-series/Saga", "/by-tag/t1", "/by-subjects/s1",
			"/by-status/unread", "/by-id", "/recent", handle + "/results",
		}

		// Every fid is walked before any goes back up, so the book is held
		// through all its listings at once.
		for i, dir := range listings {
			w.walk(rootFid, uint32(i+1), dir+"/"+p9.ls(dir)[0])
		}

		for i, dir := range listings {
			book := uint32(i + 1)
			want, up := w.walk(rootFid, 100+book, dir), 200+book

			if got := w.walk(book, up, ".."); got.Path != want.Path {
				t.Errorf(".. from the book in %s reached %q", dir, w.stat(up).Name)
			}

			if got := w.walk(rootFid, 300+book, dir+"/"+p9.ls(dir)[0]+"/.."); got.Path != want.Path {
				t.Errorf(".. within one walk through %s reached %v, want %v", dir, got, want)
			}

			parent := w.walk(rootFid, 400+book, dir+"/..")
			if got := w.walk(up, 500+book, ".."); got.Path != parent.Path {
				t.Errorf("../.. from the book in %s reached %v, want %v", dir, got, parent)
			}
		}
	})
}

// A fid stays on the book it was walked to, whatever another client does to
// the path it was walked by.
func TestWireFidsOutliveTheirPath(t *testing.T) {
	const (
		dirFid = iota + 1
		epubFid
		titleFid
		authorsFid
		publisherFid
		walkedFid
	)

	for _, c := range []struct {
		name       string
		file, edit string
		path       string // the book afterwards, or "" once deleted
	}{
		{"title rename", "/by-author/Frank Herbert/Dune/title", "Arrakis", "/by-author/Frank Herbert/Arrakis"},
		{"author rename", "/by-author/Frank Herbert/Dune/authors", "F. Herbert", "/by-author/F. Herbert/Dune"},
		{"delete", "/ctl", "delete 1", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p9, addr, _ := serveBooks(t, epubtest.Simple("Dune", "Frank Herbert"))
			w := dialWire(t, addr)

			const book = "/by-author/Frank Herbert/Dune"

			epub := p9.read(book + "/Dune - Frank Herbert.epub")
			before := w.walk(rootFid, dirFid, book)

			w.open(epubFid, book+"/Dune - Frank Herbert.epub", plan9.OREAD)
			w.open(titleFid, book+"/title", plan9.OREAD)
			w.open(authorsFid, book+"/authors", plan9.OREAD)
			w.open(publisherFid, book+"/publisher", plan9.OWRITE|plan9.OTRUNC)

			epubtest.Must(t, p9.write(c.file, c.edit, false, true))

			if books := p9.ls("/books"); c.path == "" && len(books) != 0 {
				t.Fatalf("books after delete: %q", books)
			}

			if w.readAll(epubFid) != epub {
				t.Error("open epub changed under its reader")
			}

			if title, authors := w.readAll(titleFid), w.readAll(authorsFid); title != "Dune\n" || authors != "Frank Herbert\n" {
				t.Errorf("open fields read %q and %q, want the values at open", title, authors)
			}

			w.write(publisherFid, "Chilton")
			commit := w.try(clunkCall(publisherFid))

			if c.path == "" {
				if commit.Type != plan9.Rerror {
					t.Error("an edit to a deleted book reported success")
				}

				return
			}

			if got := p9.read(c.path + "/publisher"); commit.Type == plan9.Rerror || got != "Chilton\n" {
				t.Errorf("publisher %q after a commit answered %v", got, commit)
			}

			if d := w.stat(dirFid); d.Name != filepath.Base(c.path) || d.Qid.Path != before.Path {
				t.Errorf("held directory is now %v, want the same qid named %q", d, filepath.Base(c.path))
			}

			w.walk(dirFid, walkedFid, "title")

			if got := w.stat(walkedFid).Name; got != "title" {
				t.Errorf("title walked from the held directory is named %q", got)
			}
		})
	}
}

// lib9pclient reuses a fid number once its Tclunk is sent, without waiting for
// the Rclunk.
func TestWireFidReusedBehindItsClunk(t *testing.T) {
	p9, addr, _ := serveBooks(t, epubtest.Simple("Dune", "Frank Herbert"))
	w := dialWire(t, addr)

	const (
		fid       = 1
		publisher = "/books/Dune/publisher"
	)

	// The first clunk commits an edit, so it is still working when the walk
	// arrives.
	w.open(fid, publisher, plan9.OWRITE|plan9.OTRUNC)
	w.write(fid, "Chilton")

	for i := range 200 {
		name := []string{"books", "inbox"}[i%2]

		clunk, walk := clunkCall(fid), walkCall(rootFid, fid, name)
		clunk.Tag, walk.Tag = 1, 2
		w.send(clunk, walk)

		for range 2 {
			if reply := w.recv(); reply.Type == plan9.Rerror {
				t.Fatalf("round %d: %v", i, reply)
			}
		}

		if got := w.stat(fid).Name; got != name {
			t.Fatalf("round %d: reused fid is on %q, want %q", i, got, name)
		}
	}

	if got := p9.read(publisher); got != "Chilton\n" {
		t.Errorf("publisher %q after its clunk was followed by a walk", got)
	}
}

func TestWireWstat(t *testing.T) {
	opf := epubtest.Simple("Dune", "Frank Herbert")
	p9, addr, _ := serveBooks(t, opf)
	epubtest.Must(t, p9.write("/books/Dune/tags", "t1", false, true))
	epubtest.Must(t, p9.write("/books/Dune/publisher", "Chilton Books", false, true))

	const fid = 1

	t.Run("refused", func(t *testing.T) {
		t.Skip("go9p stores any wstat in the node; unskip with the 9P server rewrite (ptah t5nv)")

		w := dialWire(t, addr)
		refuse := func(name, change string, set func(*plan9.Dir)) {
			w.walk(rootFid, fid, name)
			before := w.stat(fid)

			if w.try(wstatCall(t, fid, set)).Type != plan9.Rerror {
				t.Errorf("%s of /%s accepted", change, name)
			}

			if after := w.stat(fid); after.Name != before.Name || after.Mode != before.Mode || after.Length != before.Length {
				t.Errorf("%s of /%s left %v, was %v", change, name, after, before)
			}

			w.rpc(clunkCall(fid))
		}

		for _, name := range []string{
			"", "books", "by-tag", "by-tag/t1", "books/Dune", "books/Dune/title", "books/Dune/id", "search", "inbox", "ctl", "stats",
		} {
			refuse(name, "rename", func(d *plan9.Dir) { d.Name = "renamed" })
			refuse(name, "chmod", func(d *plan9.Dir) {
				d.Mode = 0o700
				if name != "ctl" && name != "stats" && !strings.HasPrefix(name, "books/Dune/") {
					d.Mode |= plan9.DMDIR
				}
			})
		}

		for _, name := range []string{
			"books/Dune/id", "books/Dune/pubdate", "books/Dune/Dune - Frank Herbert.epub", "stats", "log", "help",
		} {
			refuse(name, "truncation", func(d *plan9.Dir) { d.Length = 0 })
		}
	})

	// Linux v9fs turns O_TRUNC into a Twstat of length 0 that sets the mtime
	// too, so refusing either one breaks `echo x > publisher` on a mount.
	t.Run("truncation", func(t *testing.T) {
		w := dialWire(t, addr)
		truncate := func(d *plan9.Dir) { d.Length, d.Mtime = 0, uint32(time.Now().Unix()) }

		for _, f := range []struct{ name, value string }{
			{"books/Dune/publisher", "Ace"},
			{"ctl", "add-tag t2 1"},
			{"search/" + p9.clone() + "/ctl", "title:Dune"},
		} {
			w.open(fid, f.name, plan9.OWRITE)
			w.rpc(wstatCall(t, fid, truncate))
			w.write(fid, f.value+"\n")
			w.rpc(clunkCall(fid))
		}

		if got := p9.read("/books/Dune/publisher"); got != "Ace\n" {
			t.Errorf("publisher %q after truncating and writing", got)
		}

		if got := p9.read("/books/Dune/tags"); got != "t1\nt2\n" {
			t.Errorf("tags %q after truncating ctl and writing a command", got)
		}
	})

	// stat(5) lets a server read a wstat that changes nothing as a sync, which
	// is what fsync(2) sends on Linux v9fs.
	t.Run("sync", func(t *testing.T) {
		w := dialWire(t, addr)

		for _, name := range []string{"books/Dune", "books/Dune/publisher", "books/Dune/id"} {
			w.walk(rootFid, fid, name)
			w.rpc(wstatCall(t, fid, func(*plan9.Dir) {}))
			w.rpc(clunkCall(fid))
		}
	})
}

func TestWireFlush(t *testing.T) {
	_, addr, _ := serveBooks(t)

	const (
		fid      = 1
		oldtag   = 10
		flushtag = 11
	)

	flush := &plan9.Fcall{Type: plan9.Tflush, Tag: flushtag, Oldtag: oldtag}

	// flush(5) has the server answer even when nothing is waiting on oldtag.
	t.Run("nothing in flight", func(t *testing.T) {
		dialWire(t, addr).rpc(flush)
	})

	// flush(5) frees oldtag once the Rflush arrives, so a later reply to it
	// would be taken for the answer to another request. The clunk may finish or
	// be dropped, and both are correct.
	t.Run("in flight", func(t *testing.T) {
		t.Skip("go9p answers a Tflush at once and still sends the flushed reply; unskip with the 9P server rewrite (ptah t5nv)")

		w := dialWire(t, addr)
		// Ingest syncs to disk, so its clunk is still running when the flush
		// arrives.
		w.upload(fid, "dune.epub", string(epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil)))

		clunk := clunkCall(fid)
		clunk.Tag = oldtag
		w.send(clunk, flush)

		reply := w.recv()
		if reply.Tag == oldtag {
			reply = w.recv()
		}

		if reply.Type != plan9.Rflush || reply.Tag != flushtag {
			t.Fatalf("flush answered with %v", reply)
		}

		epubtest.Must(t, w.SetReadDeadline(time.Now().Add(500*time.Millisecond)))

		if stray, err := plan9.ReadFcall(w); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("after the Rflush got %v, %v", stray, err)
		}

		w.rpc(&plan9.Fcall{Type: plan9.Tstat, Tag: oldtag, Fid: rootFid})
	})
}

func TestWireDisconnect(t *testing.T) {
	t.Skip("go9p closes no fid when a connection drops; unskip with the 9P server rewrite (ptah t5nv)")

	p9, addr, root := serveBooks(t, epubtest.Simple("Dune", "Frank Herbert"))
	w := dialWire(t, addr)

	staged := func() int {
		files, err := filepath.Glob(filepath.Join(root, ".inbox-tmp", "*"))
		epubtest.Must(t, err)

		return len(files)
	}
	held := func() int { return openFiles(t, filepath.Join(root, "Frank Herbert")) }

	emma := string(epubtest.Bytes(epubtest.Simple("Emma", "Jane Austen"), nil))

	w.open(1, "books/Dune/Dune - Frank Herbert.epub", plan9.OREAD)
	w.upload(2, "emma.epub", emma[:len(emma)/2])

	if staged() != 1 || held() != 1 {
		t.Fatalf("before the disconnect: %d staged uploads and %d open books, want 1 and 1", staged(), held())
	}

	// No linger makes Close send a reset, as a client that crashed or lost its
	// network would cause.
	epubtest.Must(t, w.Conn.(*net.TCPConn).SetLinger(0))
	epubtest.Must(t, w.Close())

	for deadline := time.Now().Add(5 * time.Second); staged()+held() > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("after the disconnect: %d staged uploads and %d open books", staged(), held())
		}
	}

	if got := p9.ls("/inbox"); len(got) != 0 {
		t.Errorf("inbox lists %q after the disconnect", got)
	}

	epubtest.Must(t, p9.write("/inbox/emma.epub", emma, true, true))

	if got := p9.ls("/books"); !slices.Equal(got, []string{"Dune", "Emma"}) {
		t.Errorf("books %q after uploading again", got)
	}
}

// openFiles counts this process's open files under dir. start runs the server
// in the test's own process.
func openFiles(t *testing.T, dir string) (n int) {
	t.Helper()

	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("counting open files needs /proc:", err)
	}

	for _, fd := range fds {
		// The descriptor ReadDir itself used is gone by now.
		if target, err := os.Readlink("/proc/self/fd/" + fd.Name()); err == nil && strings.HasPrefix(target, dir+"/") {
			n++
		}
	}

	return n
}
