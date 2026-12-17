package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

// One book is edited over 9P, and each frontend has to see the edit.
func TestEditsReachEveryFrontend(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "lib")
	ninep, web := freeAddr(t), freeAddr(t)
	cfg := filepath.Join(dir, "config.toml")
	epubtest.Write(t, cfg, fmt.Appendf(nil, `
[library]
root = %q
[server]
listen = %q
[http]
listen = %q
[opds]
enable = true
[kosync]
enable = true
username = "u"
password = "p"
[log]
level = "error"
`, root, ninep, web))

	p9, stop := start(t, cfg, ninep)
	defer stop()

	epubtest.Must(t, p9.write("/inbox/new.epub", string(epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil)), true))

	docIDs := func(t *testing.T) []string {
		var state struct {
			DocumentIDs []string `json:"document_ids"`
		}

		sidecar, _ := filepath.Glob(filepath.Join(root, "*", "Dune (1)", ".sidecar", "kosync.json"))
		if len(sidecar) != 1 {
			t.Fatalf("kosync sidecars = %q, want one", sidecar)
		}

		data, err := os.ReadFile(sidecar[0])
		if err != nil || json.Unmarshal(data, &state) != nil {
			t.Fatal("kosync sidecar:", err)
		}

		return state.DocumentIDs
	}

	ids := docIDs(t)
	if code, body := kosyncDo(t, "http://"+web, "PUT", "/syncs/progress", "u",
		`{"document":"`+ids[0]+`","percentage":0.5,"progress":"p","device":"d"}`); code != http.StatusOK {
		t.Fatalf("PUT progress: %d %s", code, body)
	}

	book := "/books/Dune/"

	if err := p9.write(book+"authors", "| Herbert, Frank\n", false); err == nil {
		t.Error("an authors file naming no one was accepted")
	}

	epubtest.Must(t, p9.write(book+"authors", "\nAnn One\n\nBo Two\n", false))

	if got := p9.read(book + "authors"); got != "Ann One\nBo Two\n" {
		t.Errorf("authors = %q, want blank lines skipped", got)
	}

	epubtest.Must(t, p9.write(book+"authors", "Ann One\n", false))

	if got := p9.ls(book); !slices.Contains(got, "Dune - Ann One.epub") {
		t.Errorf("book directory = %q, want the epub renamed for its author", got)
	}

	t.Run("kosync", func(t *testing.T) {
		ids := docIDs(t)
		if len(ids) < 2 {
			t.Fatalf("document IDs after edits = %q, want the old one kept behind the new", ids)
		}

		if code, body := kosyncDo(t, "http://"+web, "GET", "/syncs/progress/"+ids[0], "u", ""); code != http.StatusOK || !strings.Contains(body, `"percentage":0.5`) {
			t.Errorf("progress under the new ID: %d %s", code, body)
		}
	})

	t.Run("OPDS", func(t *testing.T) {
		resp, err := http.Get("http://" + web + "/opds/search?q=Dune")
		epubtest.Must(t, err)

		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(body), "Ann One") {
			t.Errorf("search feed lacks the author:\n%s", body)
		}
	})
}
