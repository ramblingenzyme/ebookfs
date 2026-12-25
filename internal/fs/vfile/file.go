// Package vfile holds what the 9P tree's files share: stats, generated files,
// and the handles a file is read and edited through.
package vfile

import (
	"hash/fnv"
	"path"
	"strings"
	"time"

	"9fans.net/go/plan9"

	"github.com/ramblingenzyme/ebookfs/internal/ninep"
)

const (
	DirMode plan9.Perm = plan9.DMDIR | 0o555
	// CreatableDirMode is for a directory that accepts a Tcreate.
	CreatableDirMode plan9.Perm = plan9.DMDIR | 0o755
)

// owner owns every node.
const owner = "glenda"

// started is the modification time of a file that has none of its own.
var started = time.Now()

// Stat describes a node. identity tells it from every other node for as long as
// a client may hold it, so it must not include a name that an edit changes.
func Stat(name, identity string, mode plan9.Perm) plan9.Dir {
	h := fnv.New64a()
	h.Write([]byte(identity))

	d := plan9.Dir{
		Name: name, Mode: mode, Qid: plan9.Qid{Path: h.Sum64()},
		Uid: owner, Gid: owner, Muid: owner,
	}
	SetTime(&d, started)

	return d
}

// Node is a directory or file whose name never changes. Embed it for Stat.
type Node struct {
	Path string // from the root of the tree
	Mode plan9.Perm
}

// DirNode is a directory that accepts no new files.
func DirNode(path string) Node { return Node{path, DirMode} }

func (n Node) Name() string { return path.Base(n.Path) }

func (n Node) Stat() (plan9.Dir, error) { return Stat(n.Name(), n.Path, n.Mode), nil }

func SetTime(d *plan9.Dir, t time.Time) {
	d.Mtime = uint32(t.Unix())
	d.Atime = d.Mtime
}

// Generated is a read-only file in the root, computed on each open.
type Generated struct {
	Node
	load func() ([]byte, error)
}

func NewGenerated(name string, load func() ([]byte, error)) *Generated {
	return &Generated{Node{"/" + name, 0o444}, load}
}

// Stat computes the content for its length. The version stays 0, which tells
// Linux v9fs not to cache the file.
//
// ponytail: `ls -l stats` costs a query, and stat-then-open runs it twice. If
// that shows in a profile, cache the bytes for a short time.
func (g *Generated) Stat() (plan9.Dir, error) {
	d, err := g.Node.Stat()
	// A file that fails to load still lists, and its open reports why.
	data, _ := g.load()
	d.Length = uint64(len(data))

	return d, err
}

func (g *Generated) Open(uint8) (ninep.Handle, error) {
	data, err := g.load()
	if err != nil {
		return nil, err
	}

	return Bytes(data), nil
}

// maxCommand bounds one line, which a person types.
const maxCommand = 4096

// Command is a file that runs the line written to it when it is closed. A blank
// line runs nothing.
type Command struct {
	Node
	text func() string
	run  func(line string) error
}

// NewCommand takes the text a read returns and what a written line does.
func NewCommand(path string, text func() string, run func(line string) error) *Command {
	return &Command{Node{path, 0o644}, text, run}
}

func (c *Command) Open(uint8) (ninep.Handle, error) {
	return &commandHandle{Edit{Content: []byte(c.text()), Max: maxCommand, Commit: func(data []byte) error {
		line := strings.TrimSpace(string(data))
		if line == "" {
			return nil
		}

		return c.run(line)
	}}}, nil
}

type commandHandle struct{ Edit }

// WriteAt joins writes in the order they arrive. A mount turns >> into an
// offset at the length it last saw, which may be that of the previous command.
func (h *commandHandle) WriteAt(p []byte, _ int64) (int, error) {
	return h.Edit.WriteAt(p, int64(len(h.data)))
}
