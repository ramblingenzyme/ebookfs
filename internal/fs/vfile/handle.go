package vfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"github.com/ramblingenzyme/ebookfs/internal/ninep"
)

type ReaderAtCloser interface {
	io.ReaderAt
	io.Closer
}

type readOnly struct{ ReaderAtCloser }

// ReadOnly returns a Handle that reads r and closes it at the end.
func ReadOnly(r ReaderAtCloser) ninep.Handle { return readOnly{r} }

func (readOnly) WriteAt([]byte, int64) (int, error) { return 0, errors.New("read-only") }

func (r readOnly) Discard() { r.Close() }

type nopCloser struct{ *bytes.Reader }

func (nopCloser) Close() error { return nil }

// Bytes returns a read-only Handle over data.
func Bytes(data []byte) ninep.Handle { return ReadOnly(nopCloser{bytes.NewReader(data)}) }

// Edit is a Handle that buffers what is written and commits it on Close.
//
// ponytail: a failed commit returns its error in Rclunk, and Linux v9fs clunks
// from ->release, whose result the VFS discards. close(2) returns 0, so
// `echo 7 > rating` or a PNG written over a JPEG cover exits 0 and changes
// nothing, and only the server log says why. inbox/ commits on clunk the same
// way. Surface failures in a per-book errors file or in log/ once a Linux
// mount is the main client.
type Edit struct {
	Content []byte // what a read returns
	// Seed is what the first write lands on, so a client can append or edit in
	// the middle.
	Seed   []byte
	Max    int
	Commit func([]byte) error

	data    []byte
	written bool
	// overflowed means data is a prefix of what the client meant, so Close
	// refuses it.
	overflowed bool
}

func (e *Edit) ReadAt(p []byte, off int64) (int, error) {
	return bytes.NewReader(e.Content).ReadAt(p, off)
}

// WriteAt replaces the seed on a first write at offset 0 that is shorter, so
// that none of the old value shows after the new one. Linux v9fs never sends
// OTRUNC on 9P2000, so a replacement looks like any other write.
func (e *Edit) WriteAt(p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}

	// off comes from the client, so off+len(p) could wrap.
	if off > int64(e.Max) || len(p) > e.Max-int(off) {
		e.overflowed = true
		return 0, e.overflow()
	}

	end := int(off) + len(p)

	if !e.written {
		e.data = bytes.Clone(e.Seed)
		if off == 0 && end < len(e.data) {
			e.data = e.data[:end]
		}

		e.written = true
	}

	if end > len(e.data) {
		e.data = append(e.data, make([]byte, end-len(e.data))...)
	}

	return copy(e.data[off:], p), nil
}

func (e *Edit) overflow() error {
	return fmt.Errorf("write exceeds file size limit (%d bytes)", e.Max)
}

// Close commits nothing if nothing was written.
func (e *Edit) Close() error {
	if e.overflowed {
		return e.overflow()
	}

	if !e.written {
		return nil
	}

	return e.Commit(e.data)
}

func (e *Edit) Discard() {}
