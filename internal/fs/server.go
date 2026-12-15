// Package fs is the composition root of the 9P frontend. It assembles the
// subpackages onto a go9p filesystem and serves it, and does nothing else.
package fs

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ramblingenzyme/go9p"
	"github.com/ramblingenzyme/go9p/fs"
	"github.com/ramblingenzyme/go9p/proto"

	"github.com/ramblingenzyme/ebookfs/internal/fs/ctl"
	"github.com/ramblingenzyme/ebookfs/internal/fs/inbox"
	"github.com/ramblingenzyme/ebookfs/internal/fs/registry"
	"github.com/ramblingenzyme/ebookfs/internal/fs/vfile"
	"github.com/ramblingenzyme/ebookfs/internal/fs/views"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

type Server struct {
	ebookfs  *fs.FS
	root     *fs.StaticDir
	go9pSrv  *go9p.Server
	listen   string
	shutdown func() // closes frontend resources (search cleanup)
}

func (s *Server) Name() string { return "9P" }

func (s *Server) Serve() error {
	slog.Info("serving 9P", "listen", s.listen)
	return s.go9pSrv.Serve(s.listen)
}

// Shutdown closes the listener and waits out active connections against ctx's
// deadline, then releases the frontend's own resources.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.go9pSrv.Shutdown(ctx)
	s.shutdown()

	return err
}

// Library is the union of what the frontend's parts declare.
type Library interface {
	registry.Editor
	ctl.Library
	inbox.Ingester
	views.StatsReader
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
//
// ponytail: go9p's Wstat writes a client's new name and mode into the node,
// IgnorePermissions passes every check, and no synthetic node overrides
// WriteStat. `mv by-tag/sf by-tag/sci-fi` renames the listing without changing
// any book's tags, and the registry drifts from it until restart. Reject
// WriteStat on the synthetic nodes, or accept only a length change, once a
// client is seen doing it.
func New(lib Library, cfg Config) (*Server, error) {
	ebookfs, root := fs.NewFS("glenda", "glenda", 0o555, fs.IgnorePermissions())
	reg := registry.NewBookRegistry(ebookfs, lib)

	if err := lib.AddHook(reg); err != nil {
		return nil, fmt.Errorf("registering book registry: %w", err)
	}

	ebookfs.CreateFile = vfile.DispatchCreate

	// Each view self-registers with the registry on construction.
	allBooks := views.NewAllBooksDir(reg)
	byAuthor := views.NewByAuthorDir(reg)
	byID := views.NewByIDDir(reg)
	bySeries := views.NewBySeriesDir(reg)
	bySubjects := views.NewBySubjectsDir(reg)
	byTag := views.NewByTagDir(reg)
	byStatus := views.NewByStatusDir(reg)
	recent := views.NewRecentDir(reg)
	stats := views.NewStatsFile(ebookfs, lib)

	books, err := lib.Search(library.Query{})
	if err != nil {
		return nil, fmt.Errorf("loading books: %w", err)
	}

	reg.Load(books...)

	cmdLog := ctl.NewCommandLog(100)
	search := views.NewSearchDir(ebookfs, reg, cfg.SearchTTL, cfg.SearchMaxHandles)

	for _, n := range []fs.FSNode{
		inbox.NewInboxDir(ebookfs, lib),
		allBooks, byAuthor, byID, bySeries, bySubjects, byTag, byStatus, recent, stats,
		ctl.NewCtlFile(ebookfs, lib, cmdLog),
		ctl.NewLogFile(ebookfs, cmdLog),
		ctl.NewHelpFile(ebookfs),
		search,
	} {
		if err := root.AddChild(n); err != nil {
			return nil, fmt.Errorf("building root: %w", err)
		}
	}

	return &Server{
		ebookfs:  ebookfs,
		root:     root,
		go9pSrv:  go9p.NewServer(&serialConns{Srv: ebookfs.Server()}),
		listen:   cfg.Listen,
		shutdown: search.Close,
	}, nil
}

// serialConns works around two go9p v0.25.1 races. Drop each half once the
// fork fixes it.
//
// NewConn runs on one goroutine per accepted connection and bumps an unguarded
// id counter, so two clients connecting at once can share an id, and with it
// the per-fid write buffers that id keys.
//
// Each message is handled on its own goroutine, so a Twalk can run before the
// Tclunk sent ahead of it. plan9port's lib9pclient, and the 9fans client that
// ports it, reuse a fid number once its Tclunk is sent, and such a walk fails
// with "newfid already in use".
type serialConns struct {
	go9p.Srv
	mu sync.Mutex
}

func (s *serialConns) NewConn() go9p.Conn {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.Srv.NewConn()
}

// clunkGrace bounds the wait for a Tclunk already in flight. The handler
// deletes the fid on entry, so a few scheduler turns are enough.
const clunkGrace = 20 * time.Millisecond

// ponytail: retrying guesses that a clunk is in flight; a client that really
// reuses a live fid waits clunkGrace before its error. Handling fid-table
// messages in arrival order in the fork removes the guess.
func (s *serialConns) Walk(c go9p.Conn, t *proto.TWalk) (proto.FCall, error) {
	deadline := time.Now().Add(clunkGrace)

	for {
		resp, err := s.Srv.Walk(c, t)
		if e, ok := resp.(*proto.RError); !ok || e.Ename != "newfid already in use" || time.Now().After(deadline) {
			return resp, err
		}

		time.Sleep(time.Millisecond)
	}
}
