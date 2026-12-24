// Package cbztest builds CBZ files for tests.
package cbztest

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

// Page is the content of every comic's only page, 1.jpg.
const Page = "\xff\xd8\xff page"

// Bytes returns a comic whose ComicInfo.xml holds the elements in info, or that
// has none if info is "". It holds an entry for each name in extra too.
func Bytes(t testing.TB, info string, extra ...string) []byte {
	t.Helper()

	var b bytes.Buffer

	zw := zip.NewWriter(&b)
	add := func(name, data string) {
		w, err := zw.Create(name)
		epubtest.Must(t, err)

		_, err = w.Write([]byte(data))
		epubtest.Must(t, err)
	}

	add("1.jpg", Page)

	if info != "" {
		add("ComicInfo.xml", "<ComicInfo>"+info+"</ComicInfo>")
	}

	for _, name := range extra {
		add(name, "x")
	}

	epubtest.Must(t, zw.Close())

	return b.Bytes()
}
