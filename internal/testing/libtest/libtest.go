// Package libtest opens real libraries for the tests of packages that consume
// pkg/library. It holds what internal/testing/util cannot, since util must not
// import library.
package libtest

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/util"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func Open(t testing.TB) *library.Library {
	t.Helper()

	lib, err := library.Open(library.Config(util.TestConfig(t)))
	if err != nil {
		t.Fatalf("library.Open: %v", err)
	}

	t.Cleanup(func() { lib.Close() })

	return lib
}

func Ingest(t testing.TB, lib *library.Library, title string, authors ...string) *library.Book {
	t.Helper()
	return IngestEpub(t, lib, util.BuildTestEpub(t, title, authors...))
}

func IngestEpub(t testing.TB, lib *library.Library, data []byte) *library.Book {
	t.Helper()

	h, err := lib.CreateIngest()
	if err != nil {
		t.Fatalf("CreateIngest: %v", err)
	}

	if _, err := h.WriteAt(data, 0); err != nil {
		t.Fatalf("WriteAt: %v", err)
	}

	b, err := h.Ingest()
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}

	return b
}
