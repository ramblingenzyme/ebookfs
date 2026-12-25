package ninep

import (
	"errors"
	"io"
	"math"
	"slices"
	"strings"

	"9fans.net/go/plan9"
)

var (
	errUnknownFid = errors.New("unknown fid")
	errFidInUse   = errors.New("fid already in use")
	errPermission = errors.New("permission denied")
	errIsDir      = errors.New("is a directory")
	errNotDir     = errors.New("not a directory")
)

// fid is a client's reference to a node. Only the connection's reading
// goroutine uses last. The rest belongs to whichever request is running.
type fid struct {
	// path runs from the root to the node, so ".." goes back the way the client
	// came. One book is listed in several directories, and has no parent of its
	// own.
	path []Node
	last chan struct{} // closes once the latest request is answered

	handle Handle // nil until the fid is opened
	mode   uint8  // what it was opened with
}

func newFid(path []Node) *fid {
	last := make(chan struct{})
	close(last)

	return &fid{path: path, last: last}
}

func (f *fid) node() Node { return f.path[len(f.path)-1] }

func (f *fid) opened() bool { return f.handle != nil }

func writes(mode uint8) bool { return mode&3 == plan9.OWRITE || mode&3 == plan9.ORDWR }

func (f *fid) discard() {
	if f.opened() {
		f.handle.Discard()
	}
}

func walkPath(from []Node, names []string) (path []Node, qids []plan9.Qid, err error) {
	path = slices.Clone(from)

	for _, name := range names {
		if path, err = step(path, name); err != nil {
			return nil, qids, err
		}

		d, err := stat(path[len(path)-1])
		if err != nil {
			return nil, qids, err
		}

		qids = append(qids, d.Qid)
	}

	return path, qids, nil
}

func step(path []Node, name string) ([]Node, error) {
	dir, ok := path[len(path)-1].(Dir)
	if !ok {
		return nil, errNotDir
	}

	if name == ".." {
		return path[:max(1, len(path)-1)], nil
	}

	next, err := dir.Walk(name)
	if err != nil {
		return nil, err
	}

	return append(path, next), nil
}

// fidRequests answer the requests that work on one existing fid.
var fidRequests = map[uint8]func(*fid, *plan9.Fcall) (*plan9.Fcall, error){
	plan9.Topen:   (*fid).handleOpen,
	plan9.Tcreate: (*fid).handleCreate,
	plan9.Tread:   (*fid).handleRead,
	plan9.Twrite:  (*fid).handleWrite,
	plan9.Tclunk:  (*fid).handleClunk,
	plan9.Tremove: (*fid).handleRemove,
	plan9.Tstat:   (*fid).handleStat,
	plan9.Twstat:  (*fid).handleWstat,
}

func (f *fid) handleOpen(t *plan9.Fcall) (*plan9.Fcall, error) {
	if f.opened() {
		return nil, errors.New("fid already open")
	}

	// Taken before the open, so an edit between the two pairs new content with
	// the old version. A caching client then refetches, where the reverse would
	// keep it on old content.
	d, err := stat(f.node())
	if err != nil {
		return nil, err
	}

	if err := checkOpen(d.Mode, t.Mode); err != nil {
		return nil, err
	}

	h, err := open(f.node(), t.Mode)
	if err != nil {
		return nil, err
	}

	f.handle, f.mode = h, t.Mode

	return &plan9.Fcall{Qid: d.Qid}, nil
}

func open(n Node, mode uint8) (Handle, error) {
	switch n := n.(type) {
	case File:
		return n.Open(mode)
	case Dir:
		return &dirHandle{dir: n}, nil
	}

	return nil, errors.New("neither a file nor a directory")
}

func checkOpen(perm plan9.Perm, mode uint8) error {
	changes := writes(mode) || mode&plan9.OTRUNC != 0

	switch {
	case mode&plan9.ORCLOSE != 0: // nothing can be removed
		return errPermission
	case changes && perm&plan9.DMDIR != 0:
		return errIsDir
	case changes && perm&0o222 == 0:
		return errPermission
	}

	return nil
}

func (f *fid) handleCreate(t *plan9.Fcall) (*plan9.Fcall, error) {
	if f.opened() {
		return nil, errors.New("fid already open")
	}

	dir, ok := f.node().(Creator)
	if !ok || t.Perm&plan9.DMDIR != 0 || t.Mode&plan9.ORCLOSE != 0 {
		return nil, errPermission
	}

	if !validName(t.Name) {
		return nil, errors.New("invalid file name")
	}

	file, h, err := dir.Create(t.Name)
	if err != nil {
		return nil, err
	}

	d, err := stat(file)
	if err != nil {
		h.Discard()
		return nil, err
	}

	f.path = append(f.path, file)
	f.handle, f.mode = h, t.Mode

	return &plan9.Fcall{Qid: d.Qid}, nil
}

func validName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}

func (f *fid) handleRead(t *plan9.Fcall) (*plan9.Fcall, error) {
	if !f.opened() || f.mode&3 == plan9.OWRITE {
		return nil, errors.New("not open for reading")
	}

	if t.Offset > math.MaxInt64 {
		return &plan9.Fcall{}, nil
	}

	data := make([]byte, t.Count)

	n, err := f.handle.ReadAt(data, int64(t.Offset))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}

	return &plan9.Fcall{Data: data[:n]}, nil
}

func (f *fid) handleWrite(t *plan9.Fcall) (*plan9.Fcall, error) {
	if !f.opened() || !writes(f.mode) {
		return nil, errors.New("not open for writing")
	}

	if t.Offset > math.MaxInt64 {
		return nil, errors.New("write offset is out of range")
	}

	n, err := f.handle.WriteAt(t.Data, int64(t.Offset))
	if err != nil {
		return nil, err
	}

	return &plan9.Fcall{Count: uint32(n)}, nil
}

func (f *fid) handleClunk(*plan9.Fcall) (*plan9.Fcall, error) {
	if !f.opened() {
		return &plan9.Fcall{}, nil
	}

	return &plan9.Fcall{}, f.handle.Close()
}

// handleRemove refuses, though remove(5) clunks the fid all the same.
func (f *fid) handleRemove(*plan9.Fcall) (*plan9.Fcall, error) {
	f.discard()

	return nil, errPermission
}

func (f *fid) handleStat(*plan9.Fcall) (*plan9.Fcall, error) {
	b, err := encodeStat(f.node())

	return &plan9.Fcall{Stat: b}, err
}

func (f *fid) handleWstat(t *plan9.Fcall) (*plan9.Fcall, error) {
	want, err := plan9.UnmarshalDir(t.Stat)
	if err != nil {
		return nil, err
	}

	d, err := stat(f.node())
	if err != nil {
		return nil, err
	}

	// cp -p and mv set the mode of what they create before closing it, and rsync
	// --inplace sets the length. They stop or complain if they cannot.
	//
	// ponytail: the length is ignored, so a client that shortens what it wrote
	// keeps the tail. Pass the length to the Handle if one is seen doing it.
	if len(f.path) > 1 {
		if _, created := f.path[len(f.path)-2].(Creator); created {
			d.Mode, d.Length = want.Mode, want.Length
		}
	}

	if !allowWstat(d, *want) {
		return nil, errPermission
	}

	return &plan9.Fcall{}, nil
}

// allowWstat lets through only what needs no action, since names and lengths
// come from the tree.
//
// A truncation of a writable file is one of those. Linux v9fs sends it before
// the write of a > redirect, and the write replaces the value. v9fs sets the
// times in the same message, so those are ignored rather than refused.
func allowWstat(d, want plan9.Dir) bool {
	var untouched plan9.Dir

	untouched.Null()

	for _, s := range [][2]string{{want.Name, d.Name}, {want.Uid, d.Uid}, {want.Gid, d.Gid}} {
		if s[0] != "" && s[0] != s[1] {
			return false
		}
	}

	if want.Mode != untouched.Mode && want.Mode != d.Mode {
		return false
	}

	isDir, writable := d.Mode&plan9.DMDIR != 0, d.Mode&0o222 != 0

	return want.Length == untouched.Length || want.Length == d.Length ||
		want.Length == 0 && !isDir && writable
}
