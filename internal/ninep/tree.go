// Package ninep serves a file tree over 9P2000. The tree is whatever the root
// Dir answers when it is asked, so nothing here holds a copy of it.
package ninep

import (
	"io"

	"9fans.net/go/plan9"
)

// Node is a Dir or a File. A fid holds the Node it was walked to, so a Node
// must keep answering after its path has gone.
type Node interface {
	// Stat leaves Qid.Type to the server, which takes it from Mode.
	//
	// Mode is enforced: a file with no write bit is never opened for writing.
	Stat() (plan9.Dir, error)
}

type Dir interface {
	Node
	// Walk is never asked for "..", which returns a fid the way it came.
	Walk(name string) (Node, error)
	List() ([]Node, error)
}

// Creator is a Dir that accepts new files.
type Creator interface {
	Create(name string) (File, Handle, error)
}

type File interface {
	Node
	// Open takes the mode of a Topen: OREAD, OWRITE, ORDWR or OEXEC, and
	// perhaps OTRUNC.
	Open(mode uint8) (Handle, error)
}

// Handle is one open of a File. The server makes one call to it at a time, in
// the order the client sent them, and ends with either Close or Discard.
type Handle interface {
	io.ReaderAt
	io.WriterAt

	// Close commits what was written. The client sees its error.
	Close() error

	// Discard releases the handle and commits nothing. The client went away
	// without closing the file, so what it wrote may be incomplete.
	Discard()
}
