package cbz_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/cbz"
)

type entry struct{ name, data string }

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, entries ...entry) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), "c.cbz")
	f, err := os.Create(p)
	must(t, err)

	zw := zip.NewWriter(f)

	for _, e := range entries {
		w, err := zw.Create(e.name)
		must(t, err)
		_, err = w.Write([]byte(e.data))
		must(t, err)
	}

	must(t, zw.Close())
	must(t, f.Close())

	return p
}

func open(t *testing.T, entries ...entry) *cbz.Book {
	t.Helper()

	b, err := cbz.Open(write(t, entries...))
	must(t, err)
	t.Cleanup(func() { b.Close() })

	return b
}

func openInfo(t *testing.T, body string) *cbz.Book {
	t.Helper()

	return open(t, entry{"1.jpg", "one"}, entry{"ComicInfo.xml", "<ComicInfo>" + body + "</ComicInfo>"})
}
