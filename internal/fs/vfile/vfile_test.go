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

func TestClampRead(t *testing.T) {
	data := []byte("Hello World")

	tests := []struct {
		name   string
		offset uint64
		count  uint64
		want   string
	}{
		{"normal", 0, 5, "Hello"},
		{"middle", 6, 5, "World"},
		{"beyond end", 6, 100, "World"},
		{"at end", 11, 5, ""},
		{"past end", 20, 5, ""},
		{"zero count", 0, 0, ""},
		{"full", 0, 11, "Hello World"},
		{"overflow offset+count", 8, 1 << 62, "rld"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := vfile.ClampRead(data, tc.offset, tc.count)
			if string(got) != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWriteBufferBasic(t *testing.T) {
	w := vfile.NewWriteBuffer(100)

	// Write data.
	n, err := w.Write(1, 0, []byte("hello"), nil)
	if err != nil {
		t.Fatal(err)
	}

	if n != 5 {
		t.Errorf("n = %d", n)
	}

	// Commit.
	var committed []byte

	err = w.Commit(1, func(buf []byte) error {
		committed = buf
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if string(committed) != "hello" {
		t.Errorf("committed = %q", committed)
	}
}

func TestWriteBufferOffsetOverflow(t *testing.T) {
	w := vfile.NewWriteBuffer(10)

	// Offset alone past the max.
	_, err := w.Write(1, 11, []byte("x"), nil)
	if err == nil {
		t.Error("offset past max should error")
	}
}

func TestWriteBufferSeed(t *testing.T) {
	w := vfile.NewWriteBuffer(100)

	seed := func() []byte { return []byte("original") }

	_, err := w.Write(1, 2, []byte("XY"), seed)
	if err != nil {
		t.Fatal(err)
	}

	var committed []byte

	if err := w.Commit(1, func(buf []byte) error {
		committed = buf
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if string(committed) != "orXYinal" {
		t.Errorf("got %q", committed)
	}
}

func TestWriteBufferEmptyWrite(t *testing.T) {
	w := vfile.NewWriteBuffer(100)

	n, err := w.Write(1, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	if n != 0 {
		t.Errorf("n = %d for empty write", n)
	}
}

func TestWriteBufferCommitTextBlank(t *testing.T) {
	w := vfile.NewWriteBuffer(100)
	if _, err := w.Write(1, 0, []byte("   "), nil); err != nil {
		t.Fatal(err)
	}

	called := false

	err := w.CommitText(1, func(s string) error {
		called = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if called {
		t.Error("blank text should not call commit")
	}
}
