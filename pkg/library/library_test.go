package library_test

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type failingHook struct {
	library.HookBase
	preParse, preCommit error
}

func (h failingHook) PreParse(string, string) (string, error) { return "", h.preParse }
func (h failingHook) PreCommit(*library.Bib) error            { return h.preCommit }

func TestIngestHookErrorsAbortIngest(t *testing.T) {
	for name, h := range map[string]failingHook{
		"PreParse":  {preParse: errors.New("no")},
		"PreCommit": {preCommit: errors.New("no")},
	} {
		t.Run(name, func(t *testing.T) {
			l := open(t, t.TempDir())
			epubtest.Must(t, l.AddHook(h))

			if _, err := ingest(l, epubtest.Bytes(epubtest.Simple("T", "A"), nil)); err == nil {
				t.Fatal("Ingest succeeded despite the hook's error")
			}

			if books, err := l.Search(library.Query{}); err != nil || len(books) != 0 {
				t.Errorf("Search = %d books (err %v), want none", len(books), err)
			}
		})
	}
}

type stagedHook struct {
	library.HookBase
	staged string
}

func (h *stagedHook) PreParse(src, _ string) (string, error) {
	h.staged = src
	return "", nil
}

func TestPreParseSeesTheStagedEpub(t *testing.T) {
	l := open(t, t.TempDir())
	h := &stagedHook{}
	epubtest.Must(t, l.AddHook(h))

	mustIngest(t, l, epubtest.Simple("T", "A"))

	if filepath.Ext(h.staged) != ".epub" {
		t.Errorf("PreParse got %q, want a path with the format's extension", h.staged)
	}

	if _, err := os.Stat(h.staged); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("staged file left after ingest: %v", err)
	}
}

func TestCreateIngestFailsOnAnUnwritableInbox(t *testing.T) {
	if !epubtest.EnforcesPermissions(t) {
		return
	}

	dir := t.TempDir()
	l := open(t, dir)

	epubtest.Must(t, os.Chmod(config(dir).InboxTemp, 0o555))
	t.Cleanup(func() { _ = os.Chmod(config(dir).InboxTemp, 0o755) })

	if _, err := l.CreateIngest(); err == nil {
		t.Error("CreateIngest succeeded in a read-only inbox")
	}
}

// A directory where meta.toml goes fails the ingest after the book file is in
// place. The cleanup has to clear the pending write too, or the next open
// rebuilds the index.
func TestFailedIngestLeavesACleanIndex(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	bookDir := filepath.Join(config(dir).Root, "A", "T (1)")
	epubtest.Must(t, os.MkdirAll(filepath.Join(bookDir, "meta.toml"), 0o755))

	if _, err := ingest(l, epubtest.Bytes(epubtest.Simple("T", "A"), nil)); err == nil {
		t.Fatal("Ingest succeeded with meta.toml's name taken")
	}

	if _, err := os.Stat(bookDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("book directory left behind: %v", err)
	}

	epubtest.Must(t, l.Close())

	var logs bytes.Buffer

	defer slog.SetDefault(slog.Default())

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	open(t, dir)

	if !strings.Contains(logs.String(), "index is clean") {
		t.Errorf("reopening after a failed ingest rebuilt the index:\n%s", logs.String())
	}
}

type editHook struct {
	library.HookBase
	edited int
}

func (h *editHook) OnEdited(*library.Book, *os.Root, func() (library.Reader, error)) { h.edited++ }

// A file where the book's sidecar directory goes keeps the hook from being
// handed one, so the edit lands and the hook is skipped.
func TestEditSkipsHooksWhenSidecarsCannotOpen(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	h := &editHook{}
	epubtest.Must(t, l.AddHook(h))

	b := mustIngest(t, l, epubtest.Simple("T", "A"))
	sidecar := filepath.Join(config(dir).Root, filepath.Dir(b.Path()), ".sidecar")
	epubtest.Must(t, os.RemoveAll(sidecar))
	epubtest.Must(t, os.WriteFile(sidecar, nil, 0o644))

	rating := 3.0
	if _, err := l.Edit(b.ID(), library.Edits{Rating: &rating}); err != nil {
		t.Fatal(err)
	}

	if h.edited != 0 {
		t.Errorf("OnEdited ran %d times without sidecars", h.edited)
	}
}

// A typed-nil Reader inside the interface would make r != nil true, so a
// caller's deferred Close would panic.
func TestContentOfAMissingFileReturnsNilReader(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	b := mustIngest(t, l, epubtest.Simple("T", "A"))
	epubtest.Must(t, os.Remove(filepath.Join(config(dir).Root, b.Path())))

	r, err := l.Content(b.ID())
	if err == nil || r != nil {
		t.Errorf("Content = %#v, %v; want a nil Reader and an error", r, err)
	}
}

func TestCoverOfABookWithoutOne(t *testing.T) {
	l := open(t, t.TempDir())
	b, err := ingest(l, epubtest.Bytes(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">x</dc:identifier>
<dc:title>T</dc:title><dc:creator>A</dc:creator></metadata>
<manifest><item id="ch1" href="chapter1.xhtml" media-type="application/xhtml+xml"/></manifest>
<spine><itemref idref="ch1"/></spine>
</package>`, map[string]string{
		"OEBPS/chapter1.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body/></html>`,
		"OEBPS/cover.png":      "",
		"OEBPS/cover.xhtml":    "",
		"OEBPS/toc.ncx":        "",
	}))
	epubtest.Must(t, err)

	r, err := l.Content(b.ID())
	epubtest.Must(t, err)

	defer r.Close()

	if _, err := r.Cover(); !errors.Is(err, library.ErrNoCover) {
		t.Errorf("Cover err = %v, want ErrNoCover", err)
	}
}

// A title edit that asks for the title the book already has changes nothing,
// so the sort title the file gives stays.
func TestSameTitleEditKeepsTheSortTitle(t *testing.T) {
	l := open(t, t.TempDir())
	b := mustIngest(t, l, epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier>
<dc:title id="t">The Title</dc:title><meta refines="#t" property="file-as">Title, The</meta>
<dc:creator>A</dc:creator>`))

	b, err := l.Edit(b.ID(), library.Edits{Title: new("The Title")})
	epubtest.Must(t, err)

	if b.SortTitle() != "Title, The" {
		t.Errorf("sort title = %q, want Title, The", b.SortTitle())
	}
}
