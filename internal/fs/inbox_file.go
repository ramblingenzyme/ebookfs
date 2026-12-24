package fs

import (
	"errors"
	"log/slog"

	"github.com/ramblingenzyme/go9p/fs"
	"github.com/ramblingenzyme/go9p/proto"

	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type inboxFile struct {
	fs.BaseFile
	fid    uint64
	handle library.IngestHandle
	lib    ingester
}

func newInboxFile(f *fs.FS, lib ingester, name string, perm uint32) *inboxFile {
	return &inboxFile{
		BaseFile: *fs.NewBaseFile(vfile.NewStat(f, name, perm)),
		lib:      lib,
	}
}

func (i *inboxFile) Open(fid uint64, omode proto.Mode) error {
	slog.Debug("inbox: open", "name", i.Stat().Name, "fid", fid, "omode", omode)
	name := i.Stat().Name // Stat takes RLock, so read it before the write lock
	i.Lock()
	defer i.Unlock()

	if i.handle != nil {
		slog.Warn("inbox: open on already-open file", "name", name)
		return errors.New("file already open")
	}

	h, err := i.lib.CreateIngest(name)
	if err != nil {
		slog.Error("inbox: open failed", "name", name, "error", err)
		return err
	}

	i.handle = h
	i.fid = fid

	return nil
}

func (i *inboxFile) Write(fid uint64, offset uint64, data []byte) (uint32, error) {
	i.Lock()
	defer i.Unlock()

	if i.handle == nil || i.fid != fid {
		slog.Warn("inbox: write on file that was not opened", "fid", fid)
		return 0, errors.New("file not opened with this fid")
	}

	n, err := i.handle.WriteAt(data, int64(offset))

	return uint32(n), err
}

// teardown releases the ingest handle. The caller must not hold the lock
// through DeleteChild or Ingest, which re-enter the mutex via SetParent.
func (i *inboxFile) teardown() library.IngestHandle {
	i.Lock()
	defer i.Unlock()

	h := i.handle
	i.handle = nil
	i.fid = 0

	return h
}

func (i *inboxFile) Close(fid uint64) error {
	slog.Debug("inbox: close", "name", i.Stat().Name, "fid", fid)

	h := i.teardown()
	if h == nil {
		return nil
	}

	parent := i.Parent()
	if md, ok := parent.(fs.ModDir); ok {
		_ = md.DeleteChild(i.Stat().Name)
	}

	b, err := h.Ingest()
	if err != nil {
		slog.Error("inbox: ingest failed", "name", i.Stat().Name, "error", err)
		return err
	}

	slog.Info("inbox: ingested", "name", i.Stat().Name, "book_id", b.ID())

	return nil
}
