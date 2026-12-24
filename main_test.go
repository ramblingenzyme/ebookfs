package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/internal/testing/cbztest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/pdftest"
	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

// TestServe runs the binary as a user would: a config file, both listeners,
// and SIGINT to stop.
//
// Each subtest builds on the library the ones before it left, and the checks
// after the restart rely on all of them, so -run cannot select one alone.
func TestServe(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "lib")
	ninep, web := freeAddr(t), freeAddr(t)
	cfg := filepath.Join(dir, "config.toml")
	writeConfig := func(handleTTL string) {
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
[search]
handle_ttl = %q
max_handles = 2
[log]
level = "error"
format = "json"
[gone]
key = 1
`, root, ninep, web, handleTTL))
	}

	writeConfig("1h")

	p9, stop := start(t, cfg, ninep)
	rich := epubtest.OPF("3.0", `<dc:identifier>urn:isbn:9780000000002</dc:identifier><dc:title>Dune</dc:title><dc:creator>Brian Herbert</dc:creator>
<dc:date>2001-02-03</dc:date><meta property="belongs-to-collection" id="s">Prelude</meta><meta refines="#s" property="collection-type">series</meta>
<meta refines="#s" property="group-position">2.1</meta>`)

	for _, b := range []string{
		epubtest.Simple("Dune", "Frank Herbert"), epubtest.Simple("Emma", "Jane Austen"), epubtest.Simple("Gone", "X"),
		rich, epubtest.Simple("A1", "Y"), epubtest.Simple("A2", "Y"),
	} {
		epubtest.Must(t, p9.write("/inbox/new.epub", string(epubtest.Bytes(b, nil)), true, true))
	}

	if err := p9.write("/inbox/junk.epub", "junk", true, true); err == nil {
		t.Error("inbox accepted junk")
	}

	forged := "a\nb.epub"
	if err := p9.write("/inbox/"+forged, "junk", true, true); err == nil {
		t.Error("inbox accepted junk")
	}

	log := p9.read("/log")
	for _, want := range []string{
		`ingest "new.epub"\s+ok: added as book 1\n`,
		`ingest "junk.epub"\s+error: .*format`,
		`ingest "a\\nb.epub"\s+error: `,
	} {
		if !regexp.MustCompile(want).MatchString(log) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}

	t.Run("9P", p9.test)
	t.Run("OPDS", func(t *testing.T) { testOPDS(t, "http://"+web) })
	t.Run("kosync", func(t *testing.T) { testKOSync(t, "http://"+web, root, p9) })
	t.Run("9P concurrent", p9.concurrent)
	t.Run("9P caps", p9.caps)
	stop()

	// A restart rebuilds kosync's document map from the sidecars, recreating a
	// missing one and leaving a corrupt one for recovery by hand. It also sweeps
	// uploads a crash left in the inbox temp.
	dune, _ := filepath.Glob(filepath.Join(root, "*", "Dune Revised (1)", ".sidecar", "kosync.json"))
	os.Remove(dune[0])
	epubtest.Write(t, filepath.Join(root, ".inbox-tmp", "upload-stale"), nil)

	corrupt := filepath.Join(root, "Y", "A1 (5)", ".sidecar", "kosync.json")
	epubtest.Write(t, corrupt, []byte("{"))

	// Nothing after the restart searches, so a 1ns TTL can show handle_ttl
	// reaches search/: the handle has expired by the next clone's round trip.
	writeConfig("1ns")

	p9, stop = start(t, cfg, ninep)
	defer stop()

	idle := p9.clone()
	p9.clone()

	if got := p9.ls("/search"); len(got) != 2 || slices.Contains(got, idle) {
		t.Errorf("idle handle outlived handle_ttl: %v", got)
	}

	// Unset paths default under the root, and an unknown key is not refused.
	// adrs/0007-inbox-virtual-9p-only.md: inbox/ exists only over 9P.
	if _, err := os.Stat(filepath.Join(root, "inbox")); !os.IsNotExist(err) {
		t.Error("inbox exists on disk")
	}

	if _, err := os.Stat(filepath.Join(root, ".index.db")); err != nil {
		t.Error("index not at its default path:", err)
	}

	if _, err := os.Stat(dune[0]); err != nil {
		t.Error("missing sidecar not recreated:", err)
	}

	if data, _ := os.ReadFile(corrupt); string(data) != "{" {
		t.Errorf("corrupt sidecar rewritten: %q", data)
	}

	if _, err := os.Stat(filepath.Join(root, ".inbox-tmp", "upload-stale")); !os.IsNotExist(err) {
		t.Error("stale upload survived a restart")
	}

	if code, body := kosyncDo(t, "http://"+web, "GET", "/syncs/progress/"+emmaDoc(t, root), "u", ""); code != 200 || !strings.Contains(body, `"percentage":0.2`) {
		t.Errorf("kosync progress after restart: %d %s", code, body)
	}
}

func (p ninePClient) clone() string {
	p.t.Helper()

	return strings.TrimSpace(p.read("/search/clone"))
}

// crawl reads every file under root, so every listed entry must open. A file
// whose mode grants no write must refuse one and keep its contents.
func (p ninePClient) crawl(root string) (files int) {
	for _, name := range p.ls(root) {
		full := path.Join(root, name)

		st, err := p.fs.Stat(full)
		if err != nil {
			p.t.Errorf("stat %s: %v", full, err)
			continue
		}

		switch {
		case st.Mode&plan9.DMDIR != 0:
			files += p.crawl(full)
		case name == "clone":
		case st.Mode&0o222 == 0:
			before := p.read(full)
			if p.write(full, "x", false, true) == nil || p.read(full) != before {
				p.t.Errorf("read-only %s accepted a write", full)
			}

			files++
		default:
			p.read(full)

			files++
		}
	}

	return files
}

// A client that caches compares versions to tell whether a file changed, and
// Linux v9fs caches nothing at version 0, which generated files keep.
func (p ninePClient) versions(t *testing.T, edited, other string) {
	version := func(name string) uint32 {
		st, err := p.fs.Stat(name)
		epubtest.Must(t, err)

		return st.Qid.Vers
	}

	before := map[string]uint32{}

	for _, dir := range []string{edited, other} {
		for _, name := range p.ls(dir) {
			if before[dir+name] = version(dir + name); before[dir+name] == 0 {
				t.Errorf("%s has version 0", dir+name)
			}
		}
	}

	epubtest.Must(t, p.write(edited+"publisher", "Viking", false, true))

	for name, old := range before {
		if got := version(name); strings.HasPrefix(name, edited) != (got > old) {
			t.Errorf("%s went from version %d to %d on an edit to %s", name, old, got, edited)
		}
	}

	for _, name := range []string{"/ctl", "/log", "/stats"} {
		if got := version(name); got != 0 {
			t.Errorf("generated %s has version %d", name, got)
		}
	}
}

func (p ninePClient) test(t *testing.T) {
	p.t = t
	if got := p.ls("/books"); !slices.Equal(got, []string{"A1", "A2", "Dune", "Dune (4)", "Emma", "Gone"}) {
		t.Fatalf("books %v", got)
	}

	// The exact count catches a listing that drops entries. Adding a file to
	// the namespace changes it.
	if n := p.crawl("/"); n != 544 {
		t.Errorf("crawled %d files, want 544", n)
	}

	dune := "/books/Dune/"

	epub := p.read(dune + "Dune - Frank Herbert.epub")
	if !strings.HasPrefix(epub, "PK") {
		t.Error("epub content")
	}

	if st, err := p.fs.Stat(dune + "Dune - Frank Herbert.epub"); err != nil || st.Name != "Dune - Frank Herbert.epub" || int(st.Length) != len(epub) {
		t.Errorf("epub stat: %+v %v, want length %d", st, err, len(epub))
	}

	// adrs/0019-honour-open-truncation.md: without OTRUNC, a write appends.
	epubtest.Must(t, p.write(dune+"authors", "Brian Herbert | Herbert, Brian\n", false, false))
	epubtest.Must(t, p.write(dune+"title", "Dune Revised\n", false, true))
	dune = "/books/Dune Revised/"

	for file, want := range map[string]string{
		"authors": "Frank Herbert\nBrian Herbert | Herbert, Brian\n", "title": "Dune Revised\n", "id": "1\n",
	} {
		if got := p.read(dune + file); got != want {
			t.Errorf("%s = %q, want %q", file, got, want)
		}
	}

	fields := []string{
		"series", "Saga", "series_index", "1", "language", "fr", "publisher", "Penguin", "rights", "R",
		"subjects", "s1\ns2", "contributors", "Ed | edt", "description", "D", "tags", "t1\nt2",
		"status", "reading", "rating", "4", "cover.png", string(epubtest.PNG(3, 3)),
	}
	for i := 0; i < len(fields); i += 2 {
		epubtest.Must(t, p.write(dune+fields[i], fields[i+1], false, true))

		if got := p.read(dune + fields[i]); strings.TrimSpace(got) != fields[i+1] {
			t.Errorf("%s = %q after writing %q", fields[i], got, fields[i+1])
		}
	}

	p.versions(t, dune, "/books/Emma/")

	for _, name := range []string{"title", "cover.png"} {
		data := p.read(dune + name)
		if st, err := p.fs.Stat(dune + name); err != nil || st.Name != name || int(st.Length) != len(data) {
			t.Errorf("%s stat: %+v %v, want length %d", name, st, err, len(data))
		}
	}

	// Linux v9fs sends no OTRUNC, so a first write at offset 0 shorter than the
	// value replaces it rather than overwriting its head.
	f, err := p.fs.Open(dune+"publisher", plan9.OWRITE)
	epubtest.Must(t, err)
	_, err = f.WriteAt([]byte("Pan"), 0)
	epubtest.Must(t, err)
	epubtest.Must(t, f.Close())

	if got := p.read(dune + "publisher"); got != "Pan\n" {
		t.Errorf("publisher %q after a short write at 0", got)
	}

	bad := []string{
		"rating", "9", "rating", "abc", "status", "lost", "title", " ", "authors", "\n", "pubdate", "2000",
		"identifiers", "x=y", "description", strings.Repeat("x", 1<<20+1),
	}
	for i := 0; i < len(bad); i += 2 {
		if p.write(dune+bad[i], bad[i+1], false, true) == nil {
			t.Errorf("%s accepted %.20q", bad[i], bad[i+1])
		}
	}

	failed := p.read("/log")
	for _, name := range []string{"rating", "status", "title", "authors"} {
		if !regexp.MustCompile(`edit book \d+ ` + name + `\s+error: `).MatchString(failed) {
			t.Errorf("log lacks the refused %s edit:\n%s", name, failed)
		}
	}

	if p.write(dune+"new", "x", true, true) == nil {
		t.Error("created a file outside the inbox")
	}

	for dir, want := range map[string][]string{
		"/by-author":               {"Brian Herbert", "Frank Herbert", "Jane Austen", "X", "Y"},
		"/by-author/Brian Herbert": {"Dune", "Dune Revised"},
		"/by-author/Frank Herbert": {"Dune Revised"},
		"/by-series":               {"Prelude", "Saga"},
		"/by-series/Saga":          {"1 - Dune Revised"},
		"/by-tag":                  {"t1", "t2"},
		"/by-tag/t1":               {"Dune Revised"},
		"/by-subjects":             {"s1", "s2"},
		"/by-subjects/s1":          {"Dune Revised"},
		"/by-status":               {"reading", "unread"},
		"/by-status/reading":       {"Dune Revised"},
		"/by-id":                   {"1. Dune Revised", "2. Emma", "3. Gone", "4. Dune", "5. A1", "6. A2"},
	} {
		if got := p.ls(dir); !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", dir, got, want)
		}
	}

	for _, cmd := range []string{
		"add-tag x *", `add-tag y "1 2"`, "remove-tag y 2", "rename-tag x z", "set-status read 1",
		"set-rating 3 author:\"Jane Austen\"", `rename-author "Jane Austen" "J. Austen|Austen, J."`,
		"rename-series Saga Cycle", "delete 3", "frobnicate", "add-tag", "set-rating 9 *", "add-tag q title:nope+tag:",
		"add-tag z 1", "remove-tag nope 1", "set-status read 1", "set-rating x 1", "delete x", "delete 99",
		`rename-author "J. Austen" "|x"`, "add-tag w 2", "rename-tag w z", "add-tag q 1,a", "set-status reading id:x",
		`add-tag "open`, `add-tag x ""`, "add-tag x ,", `add-tag x " "`, "   ",
	} {
		epubtest.Must(t, p.write("/ctl", cmd, false, true))
	}
	// A trailing empty quoted argument is dropped, not passed as an empty word.
	epudtestMark := 0
	_ = epudtestMark

	epubtest.Must(t, p.write("/ctl", `add-tag emptyarg ""`, false, true))

	log := p.read("/log")
	for _, want := range []string{
		"rename-series", `unknown command "frobnicate"`, "usage: add-tag",
		"unterminated double-quoted string", "book 99: not found",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}

	// An empty quoted argument is dropped whether it ends the line or has a
	// word after it, so both commands are an arity error rather than a parse.
	for _, cmd := range []string{`add-tag emptyarg ""`, `rename-author x ""`} {
		epubtest.Must(t, p.write("/ctl", cmd, false, true))
		log = p.read("/log")

		lines := strings.Split(strings.TrimSpace(log), "\n")
		verb := strings.Fields(cmd)[0]

		if last := lines[len(lines)-1]; !strings.Contains(last, "usage: "+verb) {
			t.Errorf("%q: empty quoted argument was kept: %q", cmd, last)
		}
	}

	if got := p.read(dune + "tags"); got != "t1\nt2\nz\ny\n" {
		t.Errorf("tags after ctl %q", got)
	}

	// A comma separates ids, and a title: query selects exact titles only.
	epubtest.Must(t, p.write("/ctl", "set-rating 4 4,2", false, true))

	if a, b := p.read("/books/Dune/rating"), p.read("/books/Emma/rating"); a != "4\n" || b != "4\n" {
		t.Errorf("comma id list: Dune %q Emma %q", a, b)
	}

	epubtest.Must(t, p.write("/ctl", "set-rating 5 title:Dune", false, true))

	if a, b := p.read("/books/Dune/rating"), p.read("/books/Dune Revised/rating"); a != "5\n" || b != "4\n" {
		t.Errorf("exact title query: Dune %q Dune Revised %q", a, b)
	}

	if got := p.ls("/books"); !slices.Equal(got, []string{"A1", "A2", "Dune", "Dune Revised", "Emma"}) {
		t.Errorf("books after delete %v", got)
	}

	// Only the first level of a series index is padded, so 2.1 sorts before 10.
	epubtest.Must(t, p.write("/books/Dune/series", "Cycle", false, true))
	epubtest.Must(t, p.write(dune+"series_index", "10", false, true))

	if got := p.ls("/by-series/Cycle"); !slices.Equal(got, []string{"02.1 - Dune", "10 - Dune Revised"}) {
		t.Errorf("by-series/Cycle %v", got)
	}

	id := strings.TrimSpace(p.read("/search/clone"))
	epubtest.Must(t, p.write("/search/"+id+"/ctl", "series:Cycle+subject:s1+publisher:Pan+language:fr+id:1+tag:z+status:read", false, true))

	if got := p.ls("/search/" + id + "/results"); !slices.Equal(got, []string{"Dune Revised"}) {
		t.Errorf("search results %v", got)
	}

	for _, q := range []string{"bogus:x", "id:x", "nocolon"} {
		if p.write("/search/"+id+"/ctl", q, false, true) == nil {
			t.Errorf("bad query %q accepted", q)
		}
	}

	epubtest.Must(t, p.write("/search/"+id+"/ctl", "close", false, true))

	if _, err := p.fs.Stat("/search/" + id); err == nil {
		t.Error("closed search handle still listed")
	}

	// max_handles is 2, so a third handle evicts the oldest.
	first := p.clone()
	p.clone()
	p.clone()

	if got := len(p.ls("/search")); got != 3 || slices.Contains(p.ls("/search"), first) {
		t.Errorf("after three clones: %v", p.ls("/search"))
	}

	// The log keeps the last 100 commands.
	for range 100 {
		epubtest.Must(t, p.write("/ctl", "add-tag z 1", false, true))
	}

	log = p.read("/log")
	if strings.Contains(log, "frobnicate") {
		t.Error("log kept more than 100 commands")
	}

	if got := strings.Count(log, "add-tag z 1"); got != 100 {
		t.Errorf("log holds %d recent commands, want 100", got)
	}

	// Dates and sizes vary from run to run, so only the counts are pinned.
	stats := p.read("/stats")
	if !strings.HasPrefix(stats, "books: 5\nauthors: 4\nseries: 1\ntags: 4\n") {
		t.Errorf("stats %q", stats)
	}

	if st, err := p.fs.Stat("/stats"); err != nil || int(st.Length) != len(stats) {
		t.Errorf("stats stat: %+v %v, want length %d", st, err, len(stats))
	}

	if !strings.Contains(p.read("/help"), "rename-tag") {
		t.Error("help lacks rename-tag")
	}
}

var (
	hrefPattern   = regexp.MustCompile(`(?:href|template)="([^"]+)"`)
	optionalParam = regexp.MustCompile(`\{\w+\?\}`)
)

// caps writes each capped file exactly at its cap, which must commit, and one
// byte past, which must fail and leave the value alone.
func (p ninePClient) caps(t *testing.T) {
	p.t = t
	epubtest.Must(t, p.write("/inbox/caps.epub", string(epubtest.Bytes(epubtest.Simple("Caps", "Zed"), nil)), true, true))

	const dir = "/books/Caps/"

	png := epubtest.PNG(2, 2)
	// A decoder stops at IEND, so padding keeps the image valid at any size.
	cover := func(n int) string { return string(append(png, make([]byte, n-len(png))...)) }

	for _, c := range []struct {
		file string
		cap  int
		held int // bytes read back after a write at the cap; text gains a newline
		fill func(int) string
	}{
		{"description", 1 << 20, 1<<20 + 1, func(n int) string { return strings.Repeat("d", n) }},
		{"cover.png", 32 << 20, 32 << 20, cover},
	} {
		epubtest.Must(t, p.write(dir+c.file, c.fill(c.cap), false, true))

		if p.write(dir+c.file, c.fill(c.cap+1), false, true) == nil {
			t.Errorf("%s accepted %d bytes", c.file, c.cap+1)
		}

		if got := len(p.read(dir + c.file)); got != c.held {
			t.Errorf("%s holds %d bytes, want %d", c.file, got, c.held)
		}
	}
}

// concurrent edits one book from two writers while readers read its epub and
// publisher. A reader must never fail or see a torn epub, and neither
// writer's last value may be lost. All of them share one connection, as a
// mount does.
func (p ninePClient) concurrent(t *testing.T) {
	p.t = t

	epubtest.Must(t, p.write("/inbox/race.epub", string(epubtest.Bytes(epubtest.Simple("Race", "Zed"), nil)), true, true))

	const (
		dir    = "/books/Race/"
		rounds = 10
	)

	var writers, readers sync.WaitGroup

	for _, field := range []string{"publisher", "description"} {
		writers.Go(func() {
			for i := range rounds {
				if err := p.write(dir+field, fmt.Sprint(field, i), false, true); err != nil {
					t.Error(field, err)
				}
			}
		})
	}

	done := make(chan struct{})

	for range 3 {
		readers.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}

				data, err := p.readFile(dir + "Race - Zed.epub")
				if err == nil {
					_, err = zip.NewReader(bytes.NewReader(data), int64(len(data)))
				}

				if err == nil {
					_, err = p.readFile(dir + "publisher")
				}

				if err != nil {
					t.Error(err)
					return
				}
			}
		})
	}

	writers.Wait()
	close(done)
	readers.Wait()

	for _, field := range []string{"publisher", "description"} {
		if got, want := strings.TrimSpace(p.read(dir+field)), fmt.Sprint(field, rounds-1); got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
}

// testOPDS follows every link the catalog serves, so none may be broken.
func testOPDS(t *testing.T, base string) {
	seen := map[string]bool{}
	queue := []string{base + "/opds"}

	for len(queue) > 0 && len(seen) < 300 {
		u := queue[0]
		queue = queue[1:]

		if seen[u] {
			continue
		}

		seen[u] = true

		resp, err := http.Get(u)
		epubtest.Must(t, err)

		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s: %s", u, resp.Status)
		}

		if strings.HasPrefix(resp.Request.URL.Path, "/opds/content/") && !bytes.HasPrefix(body, []byte("PK")) {
			t.Errorf("GET %s: not an epub", u)
		}

		for _, m := range hrefPattern.FindAllStringSubmatch(string(body), -1) {
			link := strings.ReplaceAll(strings.ReplaceAll(m[1], "&amp;", "&"), "{searchTerms}", "Emma")
			// OpenSearch 1.1 has a client fill an optional parameter it has no
			// value for with the empty string.
			ref, _ := url.Parse(optionalParam.ReplaceAllString(link, ""))
			next := resp.Request.URL.ResolveReference(ref)

			if strings.HasPrefix(next.Path, "/opds") {
				queue = append(queue, next.String())
			}
		}
	}

	if len(seen) < 20 {
		t.Errorf("crawled only %d OPDS URLs", len(seen))
	}

	get := func(path string) string {
		resp, err := http.Get(base + path)
		epubtest.Must(t, err)

		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)

		return string(body)
	}

	// The 9P subtest left these five books, having deleted Gone.
	all := get("/opds/feed/all")
	for _, title := range []string{"A1", "A2", "Dune", "Dune Revised", "Emma"} {
		if !strings.Contains(all, "<title>"+title+"</title>") {
			t.Errorf("feed/all lacks %q", title)
		}
	}

	if strings.Contains(all, "<title>Gone</title>") {
		t.Error("feed/all lists a deleted book")
	}

	if found := get("/opds/search?q=Emma"); !strings.Contains(found, "<title>Emma</title>") || strings.Contains(found, "<title>Dune</title>") {
		t.Errorf("search for Emma:\n%s", found)
	}

	// adrs/0003-9p-only-write-path.md: HTTP serves no writes.
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		req, _ := http.NewRequest(method, base+"/opds/content/1/x.epub", strings.NewReader("x"))
		if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode < 400 {
			t.Errorf("%s accepted: %v %v", method, resp.Status, err)
		}
	}

	for u, want := range map[string]int{"/opds/content/99/x.epub": 404, "/opds/feed/nope": 404, "/opds/publication/999": 404, "/opds/publication/x": 404, "/opds/content/x/y": 404, "/opds/cover/99": 404, "/opds/feed/all?value=x": 404, "/opds/search?q=%20": 404} {
		if resp, err := http.Get(base + u); err != nil || resp.StatusCode != want {
			t.Errorf("GET %s: %v %v", u, resp.Status, err)
		}
	}
}

func emmaDoc(t *testing.T, root string) string {
	return documentIDs(t, filepath.Join(root, "J. Austen", "Emma (2)"))[0]
}

func testKOSync(t *testing.T, base, root string, p9 ninePClient) {
	p9.t = t
	doc := emmaDoc(t, root)
	do := func(method, path, user, body string) (int, string) {
		return kosyncDo(t, base, method, path, user, body)
	}

	if code, body := do("GET", "/syncs/progress/"+doc, "u", ""); code != 200 || strings.TrimSpace(body) != "{}" {
		t.Errorf("progress before the first sync: %d %q", code, body)
	}

	for _, c := range []struct {
		method, path, user, body string
		want                     int
	}{
		{"GET", "/healthcheck", "", "", 200},
		{"GET", "/users/auth", "u", "", 200},
		{"GET", "/users/auth", "wrong", "", 401},
		{"GET", "/users/auth", "noaccept", "", 412},
		{"GET", "/users/auth", "badaccept", "", 412},
		{"GET", "/users/auth", "v2", "", 412},
		{"GET", "/syncs/progress/" + doc, "wrong", "", 401},
		{"PUT", "/syncs/progress", "wrong", `{"document":"x"}`, 401},
		{"GET", "/syncs/progress/unknown", "u", "", 200},
		{"PUT", "/syncs/progress", "u", `{"percentage":0.1}`, 403},
		{"POST", "/users/create", "u", `{"username":"a","password":"b"}`, 402},
		{"PUT", "/syncs/progress", "u", `{"document":"` + doc + `","percentage":0.5,"progress":"p","device":"d","device_id":"i"}`, 200},
		{"PUT", "/syncs/progress", "u", `{"document":"nope","percentage":0.5,"progress":"p","device":"d"}`, 200},
		{"PUT", "/syncs/progress", "u", `{"document":"` + doc + `"}`, 403},
		{"PUT", "/syncs/progress", "u", `not json`, 400},
		{"GET", "/syncs/progress/" + doc, "u", "", 200},
	} {
		if code, body := do(c.method, c.path, c.user, c.body); code != c.want {
			t.Errorf("%s %s as %q: %d %s", c.method, c.path, c.user, code, body)
		}
	}

	for user, want := range map[string]string{"noaccept": `"code":100`, "badaccept": `"code":101`, "v2": `"code":102`} {
		if _, body := do("GET", "/users/auth", user, ""); !strings.Contains(body, want) {
			t.Errorf("accept %s: %s", user, body)
		}
	}

	for _, c := range []struct{ method, path, user, body, want string }{
		{"GET", "/healthcheck", "", "", `"state":"OK"`},
		{"GET", "/users/auth", "u", "", `"authorized":"OK"`},
		{"GET", "/users/auth", "wrong", "", `"code":2001`},
		{"POST", "/users/create", "u", `{"username":"a","password":"b"}`, `"code":2005`},
		{"PUT", "/syncs/progress", "u", `{"percentage":0.1}`, `"code":2004`},
		{"PUT", "/syncs/progress", "u", `{"document":"a:b","percentage":0.1}`, `"code":2004`},
		{"PUT", "/syncs/progress", "u", `{"document":"` + doc + `"}`, `"code":2003`},
		{"PUT", "/syncs/progress", "u", `{"document":"` + doc + `","progress":"p","device":"d"}`, `"code":2003`},
		{"PUT", "/syncs/progress", "u", `{"document":"` + doc + `","percentage":0.5,"device":"d"}`, `"code":2003`},
		{"PUT", "/syncs/progress", "u", `{"document":"` + doc + `","percentage":0.5,"progress":"p"}`, `"code":2003`},
		{"PUT", "/syncs/progress", "u", `not json`, `"code":103`},
	} {
		if code, body := do(c.method, c.path, c.user, c.body); code == 0 || !strings.Contains(body, c.want) {
			t.Errorf("%s %s body %q lacks %q (code %d)", c.method, c.path, body, c.want, code)
		}
	}

	req, _ := http.NewRequest(http.MethodGet, base+"/sync/healthcheck", nil)
	req.Header.Set("Accept", "application/vnd.koreader.v1+json")
	resp, err := http.DefaultClient.Do(req)
	epubtest.Must(t, err)
	resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type %q", ct)
	}

	if code, body := do("GET", "/syncs/progress/unknown", "u", ""); code != 200 || strings.TrimSpace(body) != "{}" {
		t.Errorf("unknown progress: %d %q", code, body)
	}

	if code, body := do("PUT", "/syncs/progress", "u", `{"document":"nope","percentage":0.5,"progress":"p","device":"d"}`); code != 200 ||
		!strings.Contains(body, `"document":"nope"`) || !strings.Contains(body, `"timestamp":`) {
		t.Errorf("unknown put: %d %q", code, body)
	} else {
		var m struct {
			Timestamp int64 `json:"timestamp"`
		}
		if json.Unmarshal([]byte(body), &m) != nil || m.Timestamp <= 0 {
			t.Errorf("unknown put timestamp: %q", body)
		}
	}

	if code, body := do("PUT", "/syncs/progress", "u", `{"document":"`+doc+`","percentage":0.5,"progress":"p","device":"d","device_id":"i"}`); code != 200 ||
		!strings.Contains(body, `"document":"`+doc+`"`) || !strings.Contains(body, `"timestamp":`) {
		t.Errorf("put: %d %q", code, body)
	}

	if code, body := do("GET", "/syncs/progress/"+doc, "u", ""); code != 200 ||
		!strings.Contains(body, `"document":"`+doc+`"`) || !strings.Contains(body, `"percentage":0.5`) ||
		!strings.Contains(body, `"progress":"p"`) || !strings.Contains(body, `"device":"d"`) || !strings.Contains(body, `"device_id":"i"`) {
		t.Errorf("get progress: %d %q", code, body)
	}

	// Progress moves the status forward only (docs/kosync.md).
	for _, step := range []struct{ pct, want string }{{"0.01", "reading"}, {"0.5", "reading"}, {"0.99", "read"}, {"0.2", "read"}} {
		do("PUT", "/syncs/progress", "u", `{"document":"`+doc+`","percentage":`+step.pct+`,"progress":"p","device":"d"}`)

		if got := p9.read("/books/Emma/status"); got != step.want+"\n" {
			t.Errorf("status after %s progress: %q", step.pct, got)
		}
	}

	// A progress save that fails on disk is a server error, and the last
	// saved progress stands.
	atomicfs.Fault = func() error { return errors.New("disk full") }
	put, putBody := do("PUT", "/syncs/progress", "u", `{"document":"`+doc+`","percentage":0.7,"progress":"p","device":"d"}`)
	atomicfs.Fault = nil

	if _, body := do("GET", "/syncs/progress/"+doc, "u", ""); put != 502 || !strings.Contains(putBody, `"code":2000`) || !strings.Contains(body, `"percentage":0.2`) {
		t.Errorf("failed save: PUT %d %s, then %s", put, putBody, body)
	}

	// Exact threshold boundaries still advance.
	for _, step := range []struct{ pct, status string }{{"0.05", "reading"}, {"0.95", "read"}} {
		epubtest.Must(t, p9.write("/books/Emma/status", "unread", false, true))
		do("PUT", "/syncs/progress", "u", `{"document":"`+doc+`","percentage":`+step.pct+`,"progress":"p","device":"d"}`)

		if got := p9.read("/books/Emma/status"); got != step.status+"\n" {
			t.Errorf("status at %s: %q, want %q", step.pct, got, step.status)
		}
	}
	// Restore the progress the restart check expects after the boundary PUTs.
	do("PUT", "/syncs/progress", "u", `{"document":"`+doc+`","percentage":0.2,"progress":"p","device":"d"}`)

	if !epubtest.EnforcesPermissions(t) {
		return
	}

	// A sidecar the server cannot read is a server error, and stays as it was.
	sidecar := filepath.Join(root, "J. Austen", "Emma (2)", ".sidecar", "kosync.json")
	before, _ := os.ReadFile(sidecar)

	epubtest.Must(t, os.Chmod(sidecar, 0))

	get, _ := do("GET", "/syncs/progress/"+doc, "u", "")
	put, _ = do("PUT", "/syncs/progress", "u", `{"document":"`+doc+`","percentage":0.3,"progress":"p","device":"d"}`)

	epubtest.Must(t, os.Chmod(sidecar, 0o644))

	if after, _ := os.ReadFile(sidecar); get != 502 || put != 502 || !bytes.Equal(before, after) {
		t.Errorf("unreadable sidecar: GET %d, PUT %d, changed %v", get, put, !bytes.Equal(before, after))
	}
}

// TestMain lets TestExitStatus run main in a child process, since a fatal
// error exits.
func TestMain(m *testing.M) {
	if os.Getenv("EBOOKFS_RUN_MAIN") != "" {
		main()
		os.Exit(0)
	}

	os.Exit(m.Run())
}

// A config that fails to load, and a frontend that cannot serve, both exit 1
// (adrs/0026-frontend-failure-kills-process.md).
func TestExitStatus(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	epubtest.Must(t, err)

	defer busy.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.toml")
	epubtest.Write(t, cfg, fmt.Appendf(nil, "[library]\nroot = %q\n[server]\nlisten = %q\n[http]\nlisten = %q\n[opds]\nenable = true\n",
		filepath.Join(dir, "lib"), freeAddr(t), busy.Addr()))

	// start overwrites os.Args, so os.Args[0] may name an installed ebookfs.
	self, err := os.Executable()
	epubtest.Must(t, err)

	for _, args := range [][]string{{"-config", filepath.Join(dir, "missing.toml")}, {"-config", cfg}} {
		cmd := exec.Command(self, args...)

		cmd.Env = append(os.Environ(), "EBOOKFS_RUN_MAIN=1")

		var exit *exec.ExitError
		if out, err := cmd.CombinedOutput(); !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
}

// One book is edited over 9P, and each frontend has to see the edit.
func TestEditsReachEveryFrontend(t *testing.T) {
	cfg, root, ninep, web := serveConfig(t)

	p9, stop := start(t, cfg, ninep)
	defer stop()

	epubtest.Must(t, p9.write("/inbox/new.epub", string(epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil)), true, true))

	docIDs := func(t *testing.T) []string { return documentIDs(t, filepath.Join(root, "*", "Dune (1)")) }

	ids := docIDs(t)
	if code, body := kosyncDo(t, "http://"+web, "PUT", "/syncs/progress", "u",
		`{"document":"`+ids[0]+`","percentage":0.5,"progress":"p","device":"d"}`); code != http.StatusOK {
		t.Fatalf("PUT progress: %d %s", code, body)
	}

	book := "/books/Dune/"

	if err := p9.write(book+"authors", "| Herbert, Frank\n", false, true); err == nil {
		t.Error("an authors file naming no one was accepted")
	}

	epubtest.Must(t, p9.write(book+"authors", "\nAnn One\n\nBo Two\n", false, true))

	if got := p9.read(book + "authors"); got != "Ann One\nBo Two\n" {
		t.Errorf("authors = %q, want blank lines skipped", got)
	}

	epubtest.Must(t, p9.write(book+"authors", "Ann One\n", false, true))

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

// A PDF goes in through the inbox, is edited, and is served by each frontend.
func TestPDFReachesEveryFrontend(t *testing.T) {
	cfg, root, ninep, web := serveConfig(t)
	p9, stop := start(t, cfg, ninep)

	upload := func(m pdf.Metadata) error {
		return p9.write("/inbox/new.pdf", string(pdftest.Bytes(t, m)), true, true)
	}

	epubtest.Must(t, upload(pdf.Metadata{Title: "Go", Authors: []string{"Ann B", "Cy D"}, AuthorSort: "B, Ann & D, Cy"}))
	epubtest.Must(t, upload(pdf.Metadata{Title: "Alone"}))

	// A PDF with no title takes the name it was copied in under.
	epubtest.Must(t, upload(pdf.Metadata{}))

	if got := p9.read("/books/new/title"); got != "new\n" {
		t.Errorf("untitled PDF's title = %q", got)
	}

	// adrs/0041: a book is a duplicate by title and authors, whatever its format.
	if p9.write("/inbox/new.epub", string(epubtest.Bytes(epubtest.OPF("3.0", `<dc:title>Go</dc:title><dc:creator>Ann B</dc:creator><dc:creator>Cy D</dc:creator>`), nil)), true, true) == nil {
		t.Error("an epub of a PDF already held was accepted")
	}

	if _, err := os.Stat(filepath.Join(root, "Unknown", "Alone (2)", "Alone.pdf")); err != nil {
		t.Error(err)
	}

	ids := documentIDs(t, filepath.Join(root, "*", "Go (1)"))
	if code, body := kosyncDo(t, "http://"+web, "PUT", "/syncs/progress", "u",
		`{"document":"`+ids[0]+`","percentage":0.5,"progress":"p","device":"d"}`); code != http.StatusOK {
		t.Fatalf("PUT progress: %d %s", code, body)
	}

	want := map[string]string{
		"title": "Go Two", "authors": "Ann B | B, Ann\nEd F | F, Ed", "series": "S", "series_index": "2.5", "language": "fr",
		"publisher": "P", "rights": "R", "subjects": "s1\ns2", "contributors": "C", "description": "D", "tags": "t", "rating": "4",
	}
	for _, name := range slices.Sorted(maps.Keys(want)) {
		if name != "title" {
			epubtest.Must(t, p9.write("/books/Go/"+name, want[name], false, true))
		}
	}

	for name, value := range map[string]string{"contributors": "C | edt", "series_index": "2.2.1", "authors": "A | X & Y\nB"} {
		if p9.write("/books/Go/"+name, value, false, true) == nil {
			t.Errorf("%s accepted %q", name, value)
		}
	}

	epubtest.Must(t, p9.write("/books/Go/title", want["title"], false, true))

	want["pubdate"], want["identifiers"] = pdftest.Pubdate, "isbn="+pdftest.ISBN

	const dir, file = "/books/Go Two/", "Go Two - Ann B & Ed F.pdf"

	check := func(when string) {
		for name, value := range want {
			if got := strings.TrimSpace(p9.read(dir + name)); got != value {
				t.Errorf("%s: %s = %q, want %q", when, name, got, value)
			}
		}

		if got := p9.ls(dir); !slices.Contains(got, file) || slices.ContainsFunc(got, func(n string) bool { return strings.HasPrefix(n, "cover") || n == "volume" }) {
			t.Errorf("%s: book directory = %q, want %q and no cover or volume", when, got, file)
		}
	}
	check("edited")
	stop()

	// start reindexes, so this reads everything back from the files.
	p9, stop = start(t, cfg, ninep)
	defer stop()

	check("reindexed")

	if code, body := kosyncDo(t, "http://"+web, "GET", "/syncs/progress/"+ids[0], "u", ""); code != http.StatusOK || !strings.Contains(body, `"percentage":0.5`) {
		t.Errorf("progress under the ID from before the edits: %d %s", code, body)
	}

	_, feed := httpGet(t, "http://"+web+"/opds/search?q=Go")

	link := regexp.MustCompile(`<link[^>]*type="application/pdf"[^>]*>`).FindString(feed)
	href := regexp.MustCompile(`href="([^"]*)"`).FindStringSubmatch(link)

	if href == nil {
		t.Fatalf("no PDF link in the search feed:\n%s", feed)
	}

	if typ, body := httpGet(t, "http://"+web+href[1]); typ != "application/pdf" || body != p9.read(dir+file) {
		t.Errorf("OPDS served %d bytes as %q, want the PDF", len(body), typ)
	}
}

// A comic goes in through the inbox, is edited, and is served by each frontend.
func TestCBZReachesEveryFrontend(t *testing.T) {
	cfg, root, ninep, web := serveConfig(t)
	p9, stop := start(t, cfg, ninep)

	upload := func(name, info string) error {
		return p9.write("/inbox/"+name, string(cbztest.Bytes(t, info)), true, true)
	}

	const issue = "<Series>Saga</Series><Number>%s</Number><Volume>%s</Volume><Writer>%s</Writer>"

	epubtest.Must(t, upload("a.cbz", fmt.Sprintf(issue, "1", "2", "Ann B")))
	epubtest.Must(t, upload("b.cbz", fmt.Sprintf(issue, "1", "1", "Ann B")))
	epubtest.Must(t, upload("Chew v01.cbz", ""))

	if upload("c.cbz", "<Title>Rescan</Title>"+fmt.Sprintf(issue, "01", "2", "Cy D")) == nil {
		t.Error("a second scan of an issue already held was accepted")
	}

	if got, want := p9.ls("/by-series/Saga"), []string{"v01 1 - Saga #1", "v02 1 - Saga #1"}; !slices.Equal(got, want) {
		t.Errorf("by-series = %q, want %q", got, want)
	}

	if got := p9.read("/books/Chew v01/title"); got != "Chew v01\n" {
		t.Errorf("untagged comic's title = %q", got)
	}

	want := map[string]string{
		"title": "The Will", "authors": "Ed F\nGi H", "series": "Saga", "volume": "2", "series_index": "10A", "language": "fr",
		"publisher": "P", "subjects": "s1\ns2", "description": "D", "tags": "t", "rating": "4",
	}
	for _, name := range slices.Sorted(maps.Keys(want)) {
		if name != "title" && name != "series_index" {
			epubtest.Must(t, p9.write("/books/Saga #1/"+name, want[name], false, true))
		}
	}

	// The volume moves the book on disk, and can be cleared and set again.
	for _, step := range [][2]string{{"\n", "Saga #001"}, {"3", "Saga v03 #001"}, {"2", "Saga v02 #001"}} {
		epubtest.Must(t, p9.write("/books/Saga #1/volume", step[0], false, true))

		if _, err := os.Stat(filepath.Join(root, "Saga", step[1]+" (1)", step[1]+".cbz")); err != nil {
			t.Errorf("volume %q: %v", step[0], err)
		}
	}

	// A title taken from the issue number changes with it.
	epubtest.Must(t, p9.write("/books/Saga #1/series_index", want["series_index"], false, true))
	epubtest.Must(t, p9.write("/books/Saga #10A/title", want["title"], false, true))

	for name, value := range map[string]string{"authors": "B, Ann", "rights": "R", "cover.jpg": "x", "volume": "two"} {
		if p9.write("/books/The Will/"+name, value, false, true) == nil {
			t.Errorf("%s accepted %q", name, value)
		}
	}

	if log := p9.read("/log"); !regexp.MustCompile(`edit book \d+ cover\.jpg\s+error: `).MatchString(log) {
		t.Errorf("log lacks the refused cover:\n%s", log)
	}

	const dir, file = "/books/The Will/", "Saga v02 #010A.cbz"

	check := func(when string) {
		for name, value := range want {
			if got := strings.TrimSpace(p9.read(dir + name)); got != value {
				t.Errorf("%s: %s = %q, want %q", when, name, got, value)
			}
		}

		if got := p9.read(dir + "cover.jpg"); got != cbztest.Page {
			t.Errorf("%s: cover = %q", when, got)
		}

		if _, err := os.Stat(filepath.Join(root, "Saga", "Saga v02 #010A (1)", file)); err != nil {
			t.Errorf("%s: %v", when, err)
		}

		if got, want := p9.ls("/by-series/Saga"), []string{"v01 01 - Saga #1", "v02 10A - The Will"}; !slices.Equal(got, want) {
			t.Errorf("%s: by-series = %q, want %q", when, got, want)
		}
	}
	check("edited")
	stop()

	// start reindexes, so this reads everything back from the files.
	p9, stop = start(t, cfg, ninep)
	defer stop()

	check("reindexed")

	if upload("d.cbz", fmt.Sprintf(issue, "10A", "2", "")) == nil {
		t.Error("a duplicate of a reindexed comic was accepted")
	}

	_, feed := httpGet(t, "http://"+web+"/opds/search?q=Will")

	link := regexp.MustCompile(`<link[^>]*type="application/vnd.comicbook\+zip"[^>]*>`).FindString(feed)
	href := regexp.MustCompile(`href="([^"]*)"`).FindStringSubmatch(link)

	if href == nil {
		t.Fatalf("no CBZ link in the search feed:\n%s", feed)
	}

	if typ, body := httpGet(t, "http://"+web+href[1]); typ != "application/vnd.comicbook+zip" || body != p9.read(dir+file) {
		t.Errorf("OPDS served %d bytes as %q, want the CBZ", len(body), typ)
	}
}

func httpGet(t *testing.T, u string) (contentType, body string) {
	t.Helper()

	resp, err := http.Get(u)
	epubtest.Must(t, err)

	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	epubtest.Must(t, err)

	return resp.Header.Get("Content-Type"), string(data)
}

// Values reach the namespace verbatim, so each listing has to turn them into
// names a client can walk, and skip the ones that name nothing.
func TestListingsNameWhatTheyHold(t *testing.T) {
	cfg, root, ninep, _ := serveConfig(t)
	p9, stop := start(t, cfg, ninep)

	books := []string{epubtest.Simple("Either/Or", "AC/DC")}
	for i := 2; i <= 7; i++ {
		books = append(books, epubtest.Simple(fmt.Sprint("R", i), "A"))
	}

	for _, b := range books {
		epubtest.Must(t, p9.write("/inbox/new.epub", string(epubtest.Bytes(b, nil)), true, true))
	}

	// A slash in a value is one entry, and the value reads back as written.
	if got := p9.read("/books/Either-Or/title"); got != "Either/Or\n" {
		t.Errorf("title %q", got)
	}

	if got := p9.ls("/by-author/AC-DC"); !slices.Equal(got, []string{"Either-Or"}) {
		t.Errorf("by-author/AC-DC %q", got)
	}

	// An author that names nothing joins no group.
	epubtest.Must(t, p9.write("/books/R7/authors", "...\n", false, true))

	if got := p9.ls("/by-author"); !slices.Equal(got, []string{"A", "AC-DC"}) {
		t.Errorf("by-author %q", got)
	}

	// A query that fails to parse leaves the last results standing.
	id := p9.clone()
	epubtest.Must(t, p9.write("/search/"+id+"/ctl", "title:R2", false, true))

	if p9.write("/search/"+id+"/ctl", "bogus:x", false, true) == nil {
		t.Error("bad query accepted")
	}

	if got := p9.ls("/search/" + id + "/results"); !slices.Equal(got, []string{"R2"}) {
		t.Errorf("results after a bad query %q", got)
	}

	stop()

	// meta.toml is hand-editable, so it can file books in any order of date
	// added, and carry a tag with a control character no epub can hold.
	added := map[string]string{"R2": "2001", "R3": "2006", "R4": "2003", "R5": "2005", "R6": "2002", "R7": "2004", "Either-Or": "2000"}
	for title, year := range added {
		meta, _ := filepath.Glob(filepath.Join(root, "*", title+" (*)", "meta.toml"))
		if len(meta) != 1 {
			t.Fatalf("meta.toml for %s: %q", title, meta)
		}

		data, err := os.ReadFile(meta[0])
		epubtest.Must(t, err)

		data = regexp.MustCompile(`(?m)^date_added = .*$`).ReplaceAll(data, []byte("date_added = "+year+"-01-01T00:00:00Z"))
		if title == "R3" {
			data = append(data, "custom_tags = [\"sci\\u0001fi\", \"kept\"]\n"...)
		}

		epubtest.Write(t, meta[0], data)
	}

	p9, stop = start(t, cfg, ninep)
	defer stop()

	if got := p9.ls("/by-tag"); !slices.Equal(got, []string{"kept"}) {
		t.Errorf("by-tag %q", got)
	}

	// recent/ holds the five newest, and the next newest fills a slot a delete
	// frees.
	if got := p9.ls("/recent"); !slices.Equal(got, []string{"R3", "R4", "R5", "R6", "R7"}) {
		t.Errorf("recent %q", got)
	}

	epubtest.Must(t, p9.write("/ctl", "delete 3", false, true))

	if got := p9.ls("/recent"); !slices.Equal(got, []string{"R2", "R4", "R5", "R6", "R7"}) {
		t.Errorf("recent after a delete %q", got)
	}
}

// A device keeps reaching its progress while the book is edited, while the
// server restarts and when a delete fails, and loses it only when the book
// goes.
func TestKOSyncFollowsTheBook(t *testing.T) {
	cfg, root, ninep, web := serveConfig(t)
	p9, stop := start(t, cfg, ninep)

	epubtest.Must(t, p9.write("/inbox/new.epub", string(epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil)), true, true))

	doc := documentIDs(t, filepath.Join(root, "*", "Dune (1)"))[0]
	put := func(doc string, pct float64, progress string) {
		t.Helper()

		body, _ := json.Marshal(map[string]any{"document": doc, "percentage": pct, "progress": progress, "device": "d"})
		if code, resp := kosyncDo(t, "http://"+web, "PUT", "/syncs/progress", "u", string(body)); code != http.StatusOK {
			t.Fatalf("PUT %s: %d %s", body, code, resp)
		}
	}
	get := func(doc string) (p struct {
		Percentage float64 `json:"percentage"`
		Progress   string  `json:"progress"`
	},
	) {
		t.Helper()

		code, body := kosyncDo(t, "http://"+web, "GET", "/syncs/progress/"+doc, "u", "")
		if code != http.StatusOK || json.Unmarshal([]byte(body), &p) != nil {
			t.Fatalf("GET %s: %d %s", doc, code, body)
		}

		return p
	}

	// KOReader reads back exactly the position it sent.
	for _, progress := range []string{"/body/DocFragment[12]/body/div/p[3]/text().42", "42", `a<b>&"c"é`} {
		put(doc, 0.3, progress)

		if got := get(doc).Progress; got != progress {
			t.Errorf("progress %q came back as %q", progress, got)
		}
	}

	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() { put(doc, 0.4+float64(i)/100, "p") })
	}

	wg.Wait()
	put(doc, 0.5, "p")

	// A title edit gives the file a new hash, and progress stays under both.
	epubtest.Must(t, p9.write("/books/Dune/title", "Dune Revised\n", false, true))

	dir := filepath.Join(root, "*", "Dune Revised (1)")
	ids := documentIDs(t, dir)

	if !slices.Contains(ids, doc) || len(ids) != 2 {
		t.Fatalf("document IDs after a title edit %q, want %q and one more", ids, doc)
	}

	for _, id := range ids {
		if got := get(id).Percentage; got != 0.5 {
			t.Errorf("progress under %s: %v", id, got)
		}
	}

	// A save to a lost sidecar writes its document IDs back, so a restart can
	// map the book again.
	sidecars, _ := filepath.Glob(filepath.Join(dir, ".sidecar", "kosync.json"))
	epubtest.Must(t, os.Remove(sidecars[0]))
	put(doc, 0.6, "p")

	if got := documentIDs(t, dir); !slices.Contains(got, doc) {
		t.Errorf("recreated sidecar holds %q, want %q", got, doc)
	}

	stop()

	p9, stop = start(t, cfg, ninep)
	defer stop()

	if got := get(doc).Percentage; got != 0.6 {
		t.Errorf("progress after a restart: %v", got)
	}

	// A delete that fails leaves the book, so the device still reaches it.
	atomicfs.Fault = func() error { return errors.New("disk full") }
	err := p9.write("/ctl", "delete 1", false, true)
	atomicfs.Fault = nil

	epubtest.Must(t, err)

	if got := get(doc).Percentage; got != 0.6 || !slices.Contains(p9.ls("/books"), "Dune Revised") {
		t.Errorf("after a failed delete: progress %v, books %q", got, p9.ls("/books"))
	}

	// Once the book goes, every ID it had is an unknown document, and a save to
	// one stores nothing.
	epubtest.Must(t, p9.write("/ctl", "delete 1", false, true))

	for _, id := range ids {
		put(id, 0.7, "p")

		if got := get(id); got.Percentage != 0 || got.Progress != "" {
			t.Errorf("%s after the delete: %+v", id, got)
		}
	}
}

// A generated name can collide with a book literally titled that way.
func TestGeneratedNamesDoNotCollideWithTitles(t *testing.T) {
	cfg, _, ninep, _ := serveConfig(t)
	p9, stop := start(t, cfg, ninep)

	defer stop()

	// Book 3 is the second "Foo", so its generated name is the first book's
	// title.
	for _, b := range []string{epubtest.Simple("Foo (3)", "Bob"), epubtest.Simple("Foo", "Alice"), epubtest.Simple("Foo", "Carol")} {
		epubtest.Must(t, p9.write("/inbox/new.epub", string(epubtest.Bytes(b, nil)), true, true))
	}

	if got := p9.ls("/books"); len(got) != 3 {
		t.Errorf("books %q, want three entries", got)
	}
}
