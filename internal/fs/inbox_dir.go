package fs

import (
	"log/slog"

	"github.com/ramblingenzyme/go9p/fs"

	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type ingester interface {
	CreateIngest(name string) (library.IngestHandle, error)
}

// creatableDir is the mode inbox alone carries; vfile says why.
const creatableDir = vfile.CreatableDirMode

// inboxDir is the write-only inbox/ directory. A client creating and writing a
// file there streams it through the library's ingest handle; the library
// notifies registered hooks when ingestion commits.
type inboxDir struct {
	fs.StaticDir
	lib ingester
}

func newInboxDir(f *fs.FS, lib ingester) *inboxDir {
	return &inboxDir{
		StaticDir: *fs.NewStaticDir(vfile.NewStat(f, "inbox", creatableDir)),
		lib:       lib,
	}
}

// Create satisfies vfile.Creator. The FS-wide DispatchCreate hook routes
// creation here, so inbox/ owns its own policy and not the tree's.
func (d *inboxDir) Create(f *fs.FS, name string, perm uint32, mode uint8) (fs.File, error) {
	slog.Debug("inbox: create", "name", name, "perm", perm, "mode", mode)
	file := newInboxFile(f, d.lib, name, perm)
	d.DeleteChild(name)

	if err := d.AddChild(file); err != nil {
		slog.Error("inbox: AddChild failed", "name", name, "error", err)
		return nil, err
	}

	return file, nil
}
