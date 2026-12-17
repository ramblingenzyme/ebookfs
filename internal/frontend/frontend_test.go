package frontend

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeHTTP struct {
	name    string
	prefix  string
	handler http.Handler
	strip   bool
	stops   int
}

func (f *fakeHTTP) Name() string                   { return f.name }
func (f *fakeHTTP) Prefix() string                 { return f.prefix }
func (f *fakeHTTP) Handler() http.Handler          { return f.handler }
func (f *fakeHTTP) Shutdown(context.Context) error { f.stops++; return nil }
func (f *fakeHTTP) StripPrefix() bool              { return f.strip }

func TestRunnerRoutesHTTPFrontends(t *testing.T) {
	echoPath := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.URL.Path) })
	runner := NewRunner(":0")

	for _, fe := range []*fakeHTTP{
		{name: "sync", prefix: "/sync", handler: echoPath, strip: true},
		{name: "opds", prefix: "/opds", handler: echoPath},
	} {
		if err := runner.RegisterHTTP(fe); err != nil {
			t.Fatalf("RegisterHTTP(%s): %v", fe.name, err)
		}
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
			rec := httptest.NewRecorder()
			runner.httpHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))

			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantCode)
			}

			if got := rec.Header().Get("Location"); got != tc.wantLocation {
				t.Errorf("Location = %q, want %q", got, tc.wantLocation)
			}

			if tc.wantPath != "" && rec.Body.String() != tc.wantPath {
				t.Errorf("handler saw path %q, want %q", rec.Body.String(), tc.wantPath)
			}
		})
	}
}
