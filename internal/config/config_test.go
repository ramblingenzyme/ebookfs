package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/config"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

func TestLoad(t *testing.T) {
	const on = "[kosync]\nenable = true\nusername = 'u'\npassword = 'p'\n"

	for body, wantErr := range map[string]string{
		"":                                                   "",
		"[library]\nroot = ''":                               "library.root is required",
		"[server]\nauth = 'shared-secret'":                   "not implemented",
		"[server]\nauth = 'x'":                               "must be",
		"[http]\nbase_url = 'books.example'":                 "absolute",
		"[http]\nbase_url = ':'":                             "not a URL",
		"[search]\nhandle_ttl = '-1s'":                       "handle_ttl",
		"[search]\nmax_handles = -1":                         "max_handles",
		"[kosync]\nenable = true":                            "username",
		"[kosync]\nenable = true\nusername='u'":              "password",
		on + "reading_threshold = 2":                         "reading_threshold",
		on + "read_threshold = -1":                           "read_threshold",
		on + "reading_threshold = 0.9\nread_threshold = 0.5": "less than",
		"[log]\nlevel = 'loud'":                              "log.level",
		"[log]\nformat = 'xml'":                              "log.format",
		"not toml =":                                         "parsing config",
	} {
		p := filepath.Join(t.TempDir(), "c.toml")
		epubtest.Must(t, os.WriteFile(p, []byte(body), 0o644))

		_, err := config.Load(p)
		if (err == nil) != (wantErr == "") || err != nil && !strings.Contains(err.Error(), wantErr) {
			t.Errorf("%q: got %v, want %q", body, err, wantErr)
		}
	}
}

func TestDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	epubtest.Must(t, os.WriteFile(p, nil, 0o644))

	c, err := config.Load(p)
	epubtest.Must(t, err)

	if c.Search.HandleTTL != 30*time.Minute || c.Search.MaxHandles != 100 {
		t.Errorf("search defaults %v %d", c.Search.HandleTTL, c.Search.MaxHandles)
	}

	if c.KOSync.ReadingThreshold != 0.05 || c.KOSync.ReadThreshold != 0.95 {
		t.Errorf("kosync defaults %v %v", c.KOSync.ReadingThreshold, c.KOSync.ReadThreshold)
	}

	if c.Library.InboxTemp != c.Library.Root+"/.inbox-tmp" || c.Library.StateDir != c.Library.Root ||
		c.Library.IndexPath != c.Library.Root+"/.index.db" {
		t.Errorf("path defaults %+v", c.Library)
	}
}

func TestValidationBoundaries(t *testing.T) {
	const on = "[kosync]\nenable = true\nusername = 'u'\npassword = 'p'\n"

	for name, tc := range map[string]struct{ body, wantErr string }{
		"zero search limits":     {"[search]\nhandle_ttl = '0s'\nmax_handles = 0", ""},
		"minus one nanosecond":   {"[search]\nhandle_ttl = '-1ns'", "handle_ttl"},
		"zero reading threshold": {on + "reading_threshold = 0\nread_threshold = 1", ""},
		"equal thresholds":       {on + "reading_threshold = 0.5\nread_threshold = 0.5", "less than"},
		"reading at one":         {on + "reading_threshold = 1\nread_threshold = 1", "less than"},
		"read at zero":           {on + "reading_threshold = 0\nread_threshold = 0", "less than"},
		"reading below zero":     {on + "reading_threshold = -1\nread_threshold = 0.5", "kosync.reading_threshold must be between"},
		"reading above one":      {on + "reading_threshold = 2\nread_threshold = 1", "kosync.reading_threshold must be between"},
		"read below zero":        {on + "reading_threshold = 0\nread_threshold = -1", "kosync.read_threshold must be between"},
		"read above one":         {on + "reading_threshold = 0\nread_threshold = 2", "kosync.read_threshold must be between"},
		"base url no host":       {"[http]\nbase_url = 'http:'", "absolute"},
		"base url no scheme":     {"[http]\nbase_url = '//host/path'", "absolute"},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "c.toml")
			epubtest.Must(t, os.WriteFile(p, []byte(tc.body), 0o644))

			_, err := config.Load(p)
			if (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("got %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestUnknownKeysAndDefaultsExpandFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	epubtest.Must(t, os.WriteFile(p, []byte("[library]\nroot = '/x'\n[gone]\nkey = 1\n"), 0o644))

	c, err := config.Load(p)
	epubtest.Must(t, err)

	if !slices.Contains(c.UnknownKeys, "gone.key") {
		t.Errorf("unknown keys %v", c.UnknownKeys)
	}
}
