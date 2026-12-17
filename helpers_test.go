package main

import (
	"crypto/md5"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"9fans.net/go/plan9"
	"9fans.net/go/plan9/client"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	epubtest.Must(t, err)

	defer l.Close()

	return l.Addr().String()
}

// start runs main until the returned stop sends SIGINT.
func start(t *testing.T, cfg, addr string) (ninePClient, func()) {
	t.Helper()

	os.Args = []string{"ebookfs", "-config", cfg, "-reindex", "-allow-smb"}
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	done := make(chan struct{})

	go func() { main(); close(done) }()

	conn, fsys := attach(t, addr)

	return ninePClient{t, fsys}, func() {
		conn.Close()

		epubtest.Must(t, syscall.Kill(os.Getpid(), syscall.SIGINT))

		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("did not stop on SIGINT")
		}
	}
}

// attach dials addr until the server is up, then attaches.
func attach(t *testing.T, addr string) (*client.Conn, *client.Fsys) {
	t.Helper()

	var (
		conn *client.Conn
		err  error
	)

	for range 100 {
		if conn, err = client.Dial("tcp", addr); err == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if err != nil {
		t.Fatal(err)
	}

	fsys, err := conn.Attach(nil, "glenda", "")
	epubtest.Must(t, err)

	return conn, fsys
}

type ninePClient struct {
	t  *testing.T
	fs *client.Fsys
}

func (p ninePClient) read(name string) string {
	p.t.Helper()

	data, err := p.readFile(name)
	if err != nil {
		p.t.Fatal(err)
	}

	return string(data)
}

// readFile is read for a goroutine, which must not call Fatal.
func (p ninePClient) readFile(name string) ([]byte, error) {
	f, err := p.fs.Open(name, plan9.OREAD)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}

	return data, nil
}

// write commits on close, so its error is the edit's. Without trunc it
// writes at the end, as an appending client would.
func (p ninePClient) write(name, data string, create, trunc bool) error {
	var (
		f   *client.Fid
		err error
	)

	switch {
	case create:
		f, err = p.fs.Create(name, plan9.OWRITE, 0o644)
	case trunc:
		f, err = p.fs.Open(name, plan9.OWRITE|plan9.OTRUNC)
	default:
		f, err = p.fs.Open(name, plan9.OWRITE)
	}

	if err != nil {
		return err
	}

	off := int64(0)
	if st, _ := f.Stat(); !trunc && !create {
		off = int64(st.Length)
	}

	if _, err := f.WriteAt([]byte(data), off); err != nil {
		f.Close()
		return err
	}

	return f.Close()
}

func (p ninePClient) ls(name string) []string {
	p.t.Helper()

	f, err := p.fs.Open(name, plan9.OREAD)
	if err != nil {
		p.t.Fatalf("open %s: %v", name, err)
	}
	defer f.Close()

	dirs, err := f.Dirreadall()
	if err != nil {
		p.t.Fatalf("readdir %s: %v", name, err)
	}

	var out []string
	for _, d := range dirs {
		out = append(out, d.Name)
	}

	slices.Sort(out)

	return out
}

func kosyncDo(t *testing.T, base, method, path, user, body string) (int, string) {
	req, _ := http.NewRequest(method, base+"/sync"+path, strings.NewReader(body))
	req.Header.Set("Accept", "application/vnd.koreader.v1+json")
	req.Header.Set("X-Auth-User", user)
	req.Header.Set("X-Auth-Key", fmt.Sprintf("%x", md5.Sum([]byte("p"))))

	if a, ok := map[string]string{"noaccept": "", "badaccept": "text/plain", "v2": "application/vnd.koreader.v2+json"}[user]; ok {
		req.Header.Set("Accept", a)
	}

	resp, err := http.DefaultClient.Do(req)
	epubtest.Must(t, err)

	defer resp.Body.Close()

	data, _ := io.ReadAll(resp.Body)

	return resp.StatusCode, string(data)
}
