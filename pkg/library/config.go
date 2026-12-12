package library

// Config is the library's storage layout. All paths but StateDir are required.
// Open creates every directory it names if missing, and refuses to open unless
// Root and InboxTemp are on one filesystem, since ingest moves a book from one
// to the other by rename.
//
// It has no serialization tags; loading it is the caller's job.
type Config struct {
	// Root holds one directory per author, and one per book beneath.
	Root string
	// InboxTemp holds uploads until they are moved under Root.
	InboxTemp string
	// IndexPath is the SQLite index, a cache of Root (adrs/0002-filesystem-as-source-of-truth.md). It
	// may be deleted; the next Open rebuilds it.
	IndexPath string
	// StateDir is where a hook keeps state outside the book directories; Setup
	// receives it. Defaults to Root if empty.
	StateDir string
}
