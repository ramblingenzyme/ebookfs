package inbox_test

import (
	"errors"
	"testing"

	gofs "github.com/ramblingenzyme/go9p/fs"

	"github.com/ramblingenzyme/ebookfs/internal/fs/inbox"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type fakeIngester struct {
	handle library.IngestHandle
	err    error
}

func (f *fakeIngester) CreateIngest(string) (library.IngestHandle, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.handle, nil
}

type fakeHandle struct {
	ingestErr error
	writes    int
}

func (h *fakeHandle) WriteAt(p []byte, off int64) (int, error) {
	h.writes++

	return len(p), nil
}

func (h *fakeHandle) Ingest() (*library.Book, error) {
	return nil, h.ingestErr
}

func newFS() *gofs.FS {
	f, _ := gofs.NewFS("glenda", "glenda", 0o555, gofs.IgnorePermissions())

	return f
}

func TestInboxFileErrors(t *testing.T) {
	f := newFS()
	ingestErr := errors.New("create failed")
	file := inbox.NewInboxFile(f, &fakeIngester{err: ingestErr}, "a.epub", 0o644)

	if err := file.Open(1, 0); !errors.Is(err, ingestErr) {
		t.Fatalf("open failure: %v", err)
	}

	if n, err := file.Write(0, 0, []byte("x")); n != 0 || err == nil {
		t.Errorf("write before open: %d %v", n, err)
	}

	if err := file.Close(1); err != nil {
		t.Errorf("close before open: %v", err)
	}

	handle := &fakeHandle{ingestErr: errors.New("ingest failed")}
	file = inbox.NewInboxFile(f, &fakeIngester{handle: handle}, "b.epub", 0o644)

	if err := file.Open(1, 0); err != nil {
		t.Fatal(err)
	}

	if err := file.Open(2, 0); err == nil {
		t.Error("opened a file twice")
	}

	if n, err := file.Write(2, 0, []byte("x")); n != 0 || err == nil {
		t.Errorf("write with wrong fid: %d %v", n, err)
	}

	if n, err := file.Write(1, 0, []byte("x")); n != 1 || err != nil || handle.writes != 1 {
		t.Errorf("write with right fid: %d %v", n, err)
	}

	if err := file.Close(1); err == nil {
		t.Error("close swallowed the ingest error")
	}

	// Close releases the handle, so the same file may be opened again.
	if err := file.Open(3, 0); err != nil {
		t.Errorf("reopen after close: %v", err)
	}
}

func TestInboxDirReplacesExistingChild(t *testing.T) {
	f := newFS()
	dir := inbox.NewInboxDir(f, &fakeIngester{})

	if _, err := dir.Create(f, "same.epub", 0o644, 0); err != nil {
		t.Fatal(err)
	}

	if _, err := dir.Create(f, "same.epub", 0o644, 0); err != nil {
		t.Fatalf("recreate: %v", err)
	}

	if children := dir.Children(); len(children) != 1 {
		t.Errorf("children %v", children)
	}
}
