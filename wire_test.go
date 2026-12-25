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
	"github.com/ramblingenzyme/ebookfs/internal/testing/wiretest"
)

// The section numbers here are the Plan 9 manual's: walk(5), flush(5), stat(5).

// upload leaves fid open on a new inbox file holding data.
func upload(w *wiretest.Conn, fid uint32, name, data string) {
	w.Walk(wiretest.RootFid, fid, "inbox")
	w.RPC(&plan9.Fcall{Type: plan9.Tcreate, Fid: fid, Name: name, Perm: 0o644, Mode: plan9.OWRITE})
	w.WriteAll(fid, data)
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
		w := wiretest.Dial(t, addr)
		// walk(5): ".." in the root is the root.
		root := w.Walk(wiretest.RootFid, 1, "books/..")
		if again := w.Walk(wiretest.RootFid, 2, ".."); again != root {
			t.Errorf(".. from the root reached %v, want %v", again, root)
		}

		if got, want := w.Walk(wiretest.RootFid, 3, "by-tag/t1/.."), w.Walk(wiretest.RootFid, 4, "by-tag"); got != want {
			t.Errorf(".. from by-tag/t1 reached %v, want %v", got, want)
		}
	})

	t.Run("from a book", func(t *testing.T) {
		w := wiretest.Dial(t, addr)
		listings := []string{
			"/books", "/by-author/Frank Herbert", "/by-series/Saga", "/by-tag/t1", "/by-subjects/s1",
			"/by-status/unread", "/by-id", "/recent", handle + "/results",
		}

		// Every fid is walked before any goes back up, so the book is held
		// through all its listings at once.
		for i, dir := range listings {
			w.Walk(wiretest.RootFid, uint32(i+1), dir+"/"+p9.ls(dir)[0])
		}

		for i, dir := range listings {
			book := uint32(i + 1)
			want, up := w.Walk(wiretest.RootFid, 100+book, dir), 200+book

			if got := w.Walk(book, up, ".."); got.Path != want.Path {
				t.Errorf(".. from the book in %s reached %q", dir, w.Stat(up).Name)
			}

			if got := w.Walk(wiretest.RootFid, 300+book, dir+"/"+p9.ls(dir)[0]+"/.."); got.Path != want.Path {
				t.Errorf(".. within one walk through %s reached %v, want %v", dir, got, want)
			}

			parent := w.Walk(wiretest.RootFid, 400+book, dir+"/..")
			if got := w.Walk(up, 500+book, ".."); got.Path != parent.Path {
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
			w := wiretest.Dial(t, addr)

			const book = "/by-author/Frank Herbert/Dune"

			epub := p9.read(book + "/Dune - Frank Herbert.epub")
			before := w.Walk(wiretest.RootFid, dirFid, book)

			w.Open(epubFid, book+"/Dune - Frank Herbert.epub", plan9.OREAD)
			w.Open(titleFid, book+"/title", plan9.OREAD)
			w.Open(authorsFid, book+"/authors", plan9.OREAD)
			w.Open(publisherFid, book+"/publisher", plan9.OWRITE|plan9.OTRUNC)

			epubtest.Must(t, p9.write(c.file, c.edit, false, true))

			if books := p9.ls("/books"); c.path == "" && len(books) != 0 {
				t.Fatalf("books after delete: %q", books)
			}

			if w.ReadAll(epubFid) != epub {
				t.Error("open epub changed under its reader")
			}

			if title, authors := w.ReadAll(titleFid), w.ReadAll(authorsFid); title != "Dune\n" || authors != "Frank Herbert\n" {
				t.Errorf("open fields read %q and %q, want the values at open", title, authors)
			}

			w.WriteAll(publisherFid, "Chilton")
			commit := w.Try(wiretest.ClunkCall(publisherFid))

			if c.path == "" {
				if commit.Type != plan9.Rerror {
					t.Error("an edit to a deleted book reported success")
				}

				return
			}

			if got := p9.read(c.path + "/publisher"); commit.Type == plan9.Rerror || got != "Chilton\n" {
				t.Errorf("publisher %q after a commit answered %v", got, commit)
			}

			if d := w.Stat(dirFid); d.Name != filepath.Base(c.path) || d.Qid.Path != before.Path {
				t.Errorf("held directory is now %v, want the same qid named %q", d, filepath.Base(c.path))
			}

			w.Walk(dirFid, walkedFid, "title")

			if got := w.Stat(walkedFid).Name; got != "title" {
				t.Errorf("title walked from the held directory is named %q", got)
			}
		})
	}
}

// lib9pclient reuses a fid number once its Tclunk is sent, without waiting for
// the Rclunk.
func TestWireFidReusedBehindItsClunk(t *testing.T) {
	p9, addr, _ := serveBooks(t, epubtest.Simple("Dune", "Frank Herbert"))
	w := wiretest.Dial(t, addr)

	const (
		fid       = 1
		publisher = "/books/Dune/publisher"
	)

	// The first clunk commits an edit, so it is still working when the walk
	// arrives.
	w.Open(fid, publisher, plan9.OWRITE|plan9.OTRUNC)
	w.WriteAll(fid, "Chilton")

	for i := range 200 {
		name := []string{"books", "inbox"}[i%2]

		clunk, walk := wiretest.ClunkCall(fid), wiretest.WalkCall(wiretest.RootFid, fid, name)
		clunk.Tag, walk.Tag = 1, 2
		w.Send(clunk, walk)

		for range 2 {
			if reply := w.Recv(); reply.Type == plan9.Rerror {
				t.Fatalf("round %d: %v", i, reply)
			}
		}

		if got := w.Stat(fid).Name; got != name {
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
		w := wiretest.Dial(t, addr)
		refuse := func(name, change string, set func(*plan9.Dir)) {
			w.Walk(wiretest.RootFid, fid, name)
			before := w.Stat(fid)

			if w.Try(wiretest.WstatCall(t, fid, set)).Type != plan9.Rerror {
				t.Errorf("%s of /%s accepted", change, name)
			}

			if after := w.Stat(fid); after.Name != before.Name || after.Mode != before.Mode || after.Length != before.Length {
				t.Errorf("%s of /%s left %v, was %v", change, name, after, before)
			}

			w.RPC(wiretest.ClunkCall(fid))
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

		refuse("books/Dune/publisher", "resize", func(d *plan9.Dir) { d.Length = 5 })
	})

	// Linux v9fs turns O_TRUNC into a Twstat of length 0 that sets the mtime
	// too, so refusing either one breaks `echo x > publisher` on a mount.
	t.Run("truncation", func(t *testing.T) {
		w := wiretest.Dial(t, addr)
		truncate := func(d *plan9.Dir) { d.Length, d.Mtime = 0, uint32(time.Now().Unix()) }

		for _, f := range []struct{ name, value string }{
			{"books/Dune/publisher", "Ace"},
			{"ctl", "add-tag t2 1"},
			{"search/" + p9.clone() + "/ctl", "title:Dune"},
		} {
			w.Open(fid, f.name, plan9.OWRITE)
			w.RPC(wiretest.WstatCall(t, fid, truncate))
			w.WriteAll(fid, f.value+"\n")
			w.RPC(wiretest.ClunkCall(fid))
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
		w := wiretest.Dial(t, addr)

		for _, name := range []string{"books/Dune", "books/Dune/publisher", "books/Dune/id"} {
			w.Walk(wiretest.RootFid, fid, name)
			w.RPC(wiretest.WstatCall(t, fid, func(*plan9.Dir) {}))
			w.RPC(wiretest.ClunkCall(fid))
		}
	})
}

// cp -p and mv set the mode of what they copy before closing it, and rsync
// --inplace sets the length.
func TestWireUploadTakesAModeAndLength(t *testing.T) {
	p9, addr, _ := serveBooks(t)
	w := wiretest.Dial(t, addr)

	epub := string(epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil))
	upload(w, 1, "dune.epub", epub)
	w.RPC(wiretest.WstatCall(t, 1, func(d *plan9.Dir) { d.Length = uint64(len(epub)) }))
	// Linux v9fs walks to a file it has created, to get a fid that is not open.
	w.Walk(wiretest.RootFid, 2, "inbox/dune.epub")
	w.RPC(wiretest.WstatCall(t, 2, func(d *plan9.Dir) { d.Mode = 0o600 }))
	w.RPC(wiretest.ClunkCall(1))

	if got := p9.ls("/books"); !slices.Equal(got, []string{"Dune"}) {
		t.Errorf("books %q", got)
	}

	if got := p9.ls("/inbox"); len(got) != 0 {
		t.Errorf("inbox lists %q after the ingest", got)
	}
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
		wiretest.Dial(t, addr).RPC(flush)
	})

	// flush(5) frees oldtag once the Rflush arrives, so a later reply to it
	// would be taken for the answer to another request. The clunk may finish or
	// be dropped, and both are correct.
	t.Run("in flight", func(t *testing.T) {
		w := wiretest.Dial(t, addr)
		// Ingest syncs to disk, so its clunk is still running when the flush
		// arrives.
		upload(w, fid, "dune.epub", string(epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil)))

		clunk := wiretest.ClunkCall(fid)
		clunk.Tag = oldtag
		w.Send(clunk, flush)

		reply := w.Recv()
		if reply.Tag == oldtag {
			reply = w.Recv()
		}

		if reply.Type != plan9.Rflush || reply.Tag != flushtag {
			t.Fatalf("flush answered with %v", reply)
		}

		epubtest.Must(t, w.SetReadDeadline(time.Now().Add(500*time.Millisecond)))

		if stray, err := plan9.ReadFcall(w); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("after the Rflush got %v, %v", stray, err)
		}

		w.RPC(&plan9.Fcall{Type: plan9.Tstat, Tag: oldtag, Fid: wiretest.RootFid})
	})
}

func TestWireDisconnect(t *testing.T) {
	p9, addr, root := serveBooks(t, epubtest.Simple("Dune", "Frank Herbert"))
	w := wiretest.Dial(t, addr)

	staged := func() int {
		files, err := filepath.Glob(filepath.Join(root, ".inbox-tmp", "*"))
		epubtest.Must(t, err)

		return len(files)
	}
	held := func() int { return openFiles(t, filepath.Join(root, "Frank Herbert")) }

	emma := string(epubtest.Bytes(epubtest.Simple("Emma", "Jane Austen"), nil))

	w.Open(1, "books/Dune/Dune - Frank Herbert.epub", plan9.OREAD)
	upload(w, 2, "emma.epub", emma[:len(emma)/2])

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

	if log := p9.read("/log"); !strings.Contains(log, "upload abandoned") {
		t.Errorf("log lacks the abandoned upload:\n%s", log)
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
