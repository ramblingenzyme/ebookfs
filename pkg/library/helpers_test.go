package library_test

import (
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func config(dir string) library.Config {
	return library.Config{Root: filepath.Join(dir, "lib"), InboxTemp: filepath.Join(dir, "tmp"), IndexPath: filepath.Join(dir, "index.db")}
}

func open(t *testing.T, dir string) *library.Library {
	t.Helper()

	l, err := library.Open(config(dir))
	epubtest.Must(t, err)

	t.Cleanup(func() { l.Close() })

	return l
}

func ingest(l *library.Library, data []byte) (*library.Book, error) {
	h, err := l.CreateIngest("")
	if err != nil {
		return nil, err
	}

	if _, err := h.WriteAt(data, 0); err != nil {
		return nil, err
	}

	return h.Ingest()
}

func mustIngest(t *testing.T, l *library.Library, opf string) *library.Book {
	t.Helper()

	b, err := ingest(l, epubtest.Bytes(opf, nil))
	epubtest.Must(t, err)

	return b
}

func errOf[T any](_ T, err error) error { return err }
