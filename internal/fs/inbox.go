package fs

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"sync"

	"github.com/ramblingenzyme/ebookfs/internal/fs/ctl"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type ingester interface {
	CreateIngest(name string) (library.IngestHandle, error)
}

// inboxDir is where a client writes a file to add it to the library. It lists
// the uploads in progress, since Linux v9fs walks to a file it has just created.
type inboxDir struct {
	vfile.Node

	lib ingester
	log *ctl.Log

	mu      sync.Mutex
	uploads map[string]*upload
}

func newInboxDir(lib ingester, log *ctl.Log) *inboxDir {
	return &inboxDir{
		Node: vfile.Node{Path: "/inbox", Mode: vfile.CreatableDirMode},
		lib:  lib, log: log, uploads: make(map[string]*upload),
	}
}

func (d *inboxDir) Walk(name string) (ninep.Node, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if u, ok := d.uploads[name]; ok {
		return u, nil
	}

	return nil, os.ErrNotExist
}

func (d *inboxDir) List() ([]ninep.Node, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	nodes := make([]ninep.Node, 0, len(d.uploads))
	for _, name := range slices.Sorted(maps.Keys(d.uploads)) {
		nodes = append(nodes, d.uploads[name])
	}

	return nodes, nil
}

// Create replaces the listing of an upload in progress under the same name.
// Both are still ingested.
func (d *inboxDir) Create(name string) (ninep.File, ninep.Handle, error) {
	staged, err := d.lib.CreateIngest(name)
	if err != nil {
		slog.Error("inbox: create failed", "name", name, "error", err)
		d.logIngest(name, "error: "+err.Error())

		return nil, nil, err
	}

	u := &upload{vfile.Node{Path: "/inbox/" + name, Mode: 0o644}}

	d.mu.Lock()
	d.uploads[name] = u
	d.mu.Unlock()

	return u, &uploadHandle{IngestHandle: staged, upload: u, inbox: d}, nil
}

func (d *inboxDir) remove(u *upload) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.uploads[u.Name()] == u {
		delete(d.uploads, u.Name())
	}
}

func (d *inboxDir) logIngest(name, result string) {
	d.log.Append(fmt.Sprintf("ingest %q", name), result)
}

type upload struct{ vfile.Node }

// Open always fails, since only the open that created the upload can write it.
func (u *upload) Open(uint8) (ninep.Handle, error) {
	return nil, errors.New("upload already in progress")
}

type uploadHandle struct {
	library.IngestHandle

	upload *upload
	inbox  *inboxDir
}

func (h *uploadHandle) ReadAt([]byte, int64) (int, error) {
	return 0, errors.New("an upload cannot be read back")
}

func (h *uploadHandle) Close() error {
	h.inbox.remove(h.upload)

	b, err := h.Ingest()
	if err != nil {
		slog.Error("inbox: ingest failed", "name", h.upload.Name(), "error", err)
		h.inbox.logIngest(h.upload.Name(), "error: "+err.Error())

		return err
	}

	slog.Info("inbox: ingested", "name", h.upload.Name(), "book_id", b.ID())
	h.inbox.logIngest(h.upload.Name(), fmt.Sprintf("ok: added as book %d", b.ID()))

	return nil
}

func (h *uploadHandle) Discard() {
	h.inbox.remove(h.upload)
	h.inbox.logIngest(h.upload.Name(), "error: upload abandoned before it was closed")
	h.IngestHandle.Discard()
	slog.Warn("inbox: upload abandoned before it was closed", "name", h.upload.Name())
}
