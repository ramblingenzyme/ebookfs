package frontend_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/frontend"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

// fake serves until Shutdown, or returns at once when early is set. A stuck
// fake ignores Shutdown, which returns err.
type fake struct {
	name, prefix        string
	early, strip, stuck bool
	err                 error
	stop                chan struct{}
	stopped             bool
}

func newFake(name string) *fake {
	return &fake{name: name, prefix: "/" + name, stop: make(chan struct{})}
}

func (f *fake) Name() string { return f.name }

func (f *fake) Serve() error {
	if !f.early {
		<-f.stop
	}

	return nil
}

func (f *fake) Shutdown(context.Context) error {
	if !f.stopped && !f.stuck {
		close(f.stop)
	}

	f.stopped = true

	return f.err
}

func (f *fake) Prefix() string        { return f.prefix }
func (f *fake) StripPrefix() bool     { return f.strip }
func (f *fake) Handler() http.Handler { return http.NotFoundHandler() }

// adrs/0026-frontend-failure-kills-process.md
func TestEarlyExitStopsEveryFrontend(t *testing.T) {
	r := frontend.NewRunner("127.0.0.1:0")
	dying, other, web := newFake("dying"), newFake("other"), newFake("web")
	dying.early, web.strip = true, true

	r.Register(dying)
	r.Register(other)

	epubtest.Must(t, r.RegisterHTTP(web))

	err := r.Run(context.Background(), time.Second)
	if err == nil || !strings.Contains(err.Error(), "dying stopped serving before shutdown") {
		t.Fatalf("Run: %v", err)
	}

	if !other.stopped || !web.stopped {
		t.Error("a surviving frontend was not shut down")
	}
}

func TestCancelStopsCleanly(t *testing.T) {
	r := frontend.NewRunner("")
	f := newFake("f")
	r.Register(f)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := r.Run(ctx, time.Second); err != nil || !f.stopped {
		t.Fatalf("Run: %v, stopped %v", err, f.stopped)
	}

	if err := r.RegisterHTTP(newFake("h")); err == nil {
		t.Error("HTTP frontend registered without a listener")
	}

	r = frontend.NewRunner("127.0.0.1:0")
	_ = r.RegisterHTTP(newFake("h")) // the duplicate below is what fails

	if err := r.RegisterHTTP(newFake("h")); err == nil {
		t.Error("duplicate prefix registered")
	}
}

// A busy HTTP port fails the run like any frontend exit, and shutdown reports
// every frontend that errs or overruns the deadline.
func TestFailuresAreReported(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	epubtest.Must(t, err)

	defer busy.Close()

	r := frontend.NewRunner(busy.Addr().String())
	stuck, web := newFake("stuck"), newFake("web")
	stuck.stuck, stuck.err, web.err = true, errors.New("boom"), errors.New("boom")

	t.Cleanup(func() { close(stuck.stop) })
	r.Register(stuck)

	epubtest.Must(t, r.RegisterHTTP(web))

	err = r.Run(context.Background(), 50*time.Millisecond)
	for _, want := range []string{"HTTP server:", "stopping web: boom", "stopping stuck: boom", "1 frontend(s) still running"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Run error lacks %q: %v", want, err)
		}
	}
}

type fakeHTTP struct {
	name, prefix string
	handler      http.Handler
	strip        bool
}

func (f *fakeHTTP) Name() string                   { return f.name }
func (f *fakeHTTP) Prefix() string                 { return f.prefix }
func (f *fakeHTTP) Handler() http.Handler          { return f.handler }
func (f *fakeHTTP) Shutdown(context.Context) error { return nil }
func (f *fakeHTTP) StripPrefix() bool              { return f.strip }

func TestRunnerRoutesHTTPFrontends(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	epubtest.Must(t, err)

	addr := l.Addr().String()
	l.Close()

	echoPath := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.URL.Path) })
	r := frontend.NewRunner(addr)

	for _, fe := range []*fakeHTTP{
		{name: "sync", prefix: "/sync", handler: echoPath, strip: true},
		{name: "opds", prefix: "/opds", handler: echoPath},
	} {
		epubtest.Must(t, r.RegisterHTTP(fe))
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)

	go func() { done <- r.Run(ctx, time.Second) }()

	defer func() {
		cancel()

		if err := <-done; err != nil {
			t.Error(err)
		}
	}()

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string) (*http.Response, error) { return client.Get("http://" + addr + path) }

	for range 100 {
		if resp, err := get("/"); err == nil {
			resp.Body.Close()
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	for _, tc := range []struct {
		path, wantPath, wantLocation string
		wantCode                     int
	}{
		{path: "/sync/healthcheck", wantCode: http.StatusOK, wantPath: "/healthcheck"},
		{path: "/sync", wantCode: http.StatusMovedPermanently, wantLocation: "/sync/"},
		{path: "/opds/feed", wantCode: http.StatusOK, wantPath: "/opds/feed"},
		{path: "/opds", wantCode: http.StatusOK, wantPath: "/opds"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			resp, err := get(tc.path)
			epubtest.Must(t, err)

			defer resp.Body.Close()

			body, _ := io.ReadAll(resp.Body)

			if resp.StatusCode != tc.wantCode {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantCode)
			}

			if got := resp.Header.Get("Location"); got != tc.wantLocation {
				t.Errorf("Location = %q, want %q", got, tc.wantLocation)
			}

			if tc.wantPath != "" && string(body) != tc.wantPath {
				t.Errorf("handler saw path %q, want %q", body, tc.wantPath)
			}
		})
	}
}
