// Package fs is the 9P frontend. It lays the library out as a tree of
// directories and files, and New serves it.
package fs

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/catalog"
	"github.com/ramblingenzyme/ebookfs/internal/fs/ctl"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/ninep"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type Server struct {
	ninep  *ninep.Server
	search *searchDir
	listen string
}

func (s *Server) Name() string { return "9P" }

func (s *Server) Serve() error {
	l, err := net.Listen("tcp", s.listen)
	if err != nil {
		return err
	}

	slog.Info("serving 9P", "listen", s.listen)

	return s.ninep.Serve(l)
}

// Shutdown closes the listener and waits for the requests in progress until
// ctx's deadline, then releases the frontend's own resources.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.ninep.Shutdown(ctx)
	s.search.Close()

	return err
}

// Library is the union of what the frontend's parts declare.
type Library interface {
	book.Library
	ctl.Library
	ingester
	statsReader
	AddHook(library.Hook) error
}

type Config struct {
	Listen string

	// A zero SearchTTL leaves handles unexpiring, and a zero SearchMaxHandles
	// leaves them uncapped. Zero on both leaves no cleanup worker running.
	SearchTTL        time.Duration
	SearchMaxHandles int
}

// New wires everything without starting the listener, so the wiring can be
// tested without blocking.
func New(lib Library, cfg Config) (*Server, error) {
	books := catalog.New()
	if err := lib.AddHook(books); err != nil {
		return nil, fmt.Errorf("registering book catalog: %w", err)
	}

	all, err := lib.Search(library.Query{})
	if err != nil {
		return nil, fmt.Errorf("loading books: %w", err)
	}

	books.Load(all)

	src := &book.Source{Catalog: books, Library: lib}
	search := newSearchDir(src, lib, cfg.SearchTTL, cfg.SearchMaxHandles)
	cmdLog := ctl.NewCommandLog(100)

	root, err := newRootDir(
		newBooksDir(src), newByAuthorDir(src), newByIDDir(src), newBySeriesDir(src),
		newBySubjectsDir(src), newByTagDir(src), newByStatusDir(src), newRecentDir(src),
		search, newInboxDir(lib), newStatsFile(lib),
		ctl.NewCtlFile(lib, cmdLog), ctl.NewLogFile(cmdLog), ctl.NewHelpFile(),
	)
	if err != nil {
		return nil, fmt.Errorf("building root: %w", err)
	}

	return &Server{ninep: ninep.NewServer(root), search: search, listen: cfg.Listen}, nil
}

type rootDir struct {
	vfile.Node

	nodes  []ninep.Node
	byName map[string]ninep.Node
}

// newRootDir reads each node's name once. A file manager on a mount keeps
// probing the root for names such as .Trash, and asking every node on each
// probe would run the stats file's query.
func newRootDir(nodes ...ninep.Node) (*rootDir, error) {
	d := &rootDir{vfile.DirNode("/"), nodes, make(map[string]ninep.Node, len(nodes))}

	for _, n := range nodes {
		s, err := n.Stat()
		if err != nil {
			return nil, err
		}

		d.byName[s.Name] = n
	}

	return d, nil
}

func (d *rootDir) List() ([]ninep.Node, error) { return d.nodes, nil }

func (d *rootDir) Walk(name string) (ninep.Node, error) {
	if n, ok := d.byName[name]; ok {
		return n, nil
	}

	return nil, os.ErrNotExist
}
