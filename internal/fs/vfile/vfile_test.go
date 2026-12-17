package vfile_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/ramblingenzyme/go9p/fs"

	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
)

var errLoad = errors.New("load failed")

func newFS() *fs.FS {
	f, _ := fs.NewFS("glenda", "glenda", 0o555, fs.IgnorePermissions())

	return f
}

type closeSpy struct {
	*bytes.Reader
	closed bool
}

func (r *closeSpy) Close() error {
	r.closed = true
	return nil
}

func TestReadAtFile(t *testing.T) {
	stat := vfile.NewStat(newFS(), "reader", 0o444)

	failing := vfile.NewReadAtFile(stat, func() (vfile.ReaderAtCloser, error) { return nil, errLoad })
	if err := failing.Open(1, 0); !errors.Is(err, errLoad) {
		t.Errorf("Open err = %v, want the open func's", err)
	}

	r := &closeSpy{Reader: bytes.NewReader([]byte("data"))}
	f := vfile.NewReadAtFile(stat, func() (vfile.ReaderAtCloser, error) { return r, nil })

	if _, err := f.Read(1, 0, 4); err == nil {
		t.Error("Read of an unopened fid succeeded")
	}

	if err := f.Open(1, 0); err != nil {
		t.Fatal(err)
	}

	if got, err := f.Read(1, 0, 4); err != nil || string(got) != "data" {
		t.Errorf("Read = %q, %v", got, err)
	}

	_ = f.Close(1)

	if !r.closed {
		t.Error("Close left the fid's reader open")
	}
}

func TestSnapshotFile(t *testing.T) {
	stat := vfile.NewStat(newFS(), "snap", 0o444)

	failing := vfile.NewSnapshotFile(stat, func() ([]byte, error) { return nil, errLoad })
	if err := failing.Open(1, 0); !errors.Is(err, errLoad) {
		t.Errorf("Open err = %v, want the load func's", err)
	}

	f := vfile.NewSnapshotFile(stat, func() ([]byte, error) { return []byte("data"), nil })

	if _, err := f.Read(1, 0, 4); err == nil {
		t.Error("Read of an unopened fid succeeded")
	}

	if err := f.Open(1, 0); err != nil {
		t.Fatal(err)
	}

	if got, err := f.Read(1, 0, 4); err != nil || string(got) != "data" {
		t.Errorf("Read = %q, %v", got, err)
	}
}
