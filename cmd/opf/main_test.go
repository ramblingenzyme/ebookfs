package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

func TestPrintsPackageVerbatim(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	opf := epubtest.Simple("T", "A")
	epubtest.Write(t, p, epubtest.Bytes(opf, nil))

	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w

	os.Args = []string{"opf", p}

	main()

	os.Stdout = stdout

	w.Close()

	if got, _ := io.ReadAll(r); string(got) != opf {
		t.Fatalf("printed:\n%s", got)
	}

	if run(filepath.Join(t.TempDir(), "missing")) == nil {
		t.Error("missing file")
	}
}
