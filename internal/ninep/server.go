package ninep

import (
	"context"
	"net"
	"sync"
	"time"
)

type Server struct {
	root Dir

	mu       sync.Mutex
	closed   bool
	listener net.Listener
	conns    map[net.Conn]struct{}
	active   sync.WaitGroup
}

func NewServer(root Dir) *Server {
	return &Server{root: root, conns: make(map[net.Conn]struct{})}
}

// Serve accepts connections on l until Shutdown, then returns nil. It closes l,
// and returns at once if Shutdown came first.
func (s *Server) Serve(l net.Listener) error {
	defer l.Close()

	s.mu.Lock()
	s.listener = l
	closed := s.closed
	s.mu.Unlock()

	if closed {
		return nil
	}

	for {
		nc, err := l.Accept()
		if err != nil {
			s.mu.Lock()
			defer s.mu.Unlock()

			if s.closed {
				return nil
			}

			return err
		}

		s.start(nc)
	}
}

func (s *Server) start(nc net.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		nc.Close()
		return
	}

	s.conns[nc] = struct{}{}
	s.active.Go(func() {
		newConn(nc, s.root).serve()

		s.mu.Lock()
		delete(s.conns, nc)
		s.mu.Unlock()
	})
}

// Shutdown stops accepting connections and requests, and waits for the
// requests already received to be answered. At ctx's deadline it closes the
// connections still busy and returns ctx's error.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true

	if s.listener != nil {
		s.listener.Close()
	}

	// Only the read side expires, so replies still go out.
	for nc := range s.conns {
		_ = nc.SetReadDeadline(time.Now())
	}
	s.mu.Unlock()

	idle := make(chan struct{})

	go func() {
		s.active.Wait()
		close(idle)
	}()

	select {
	case <-idle:
		return nil
	case <-ctx.Done():
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for nc := range s.conns {
		nc.Close()
	}

	return ctx.Err()
}
