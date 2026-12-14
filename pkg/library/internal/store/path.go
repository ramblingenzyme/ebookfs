package store

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ramblingenzyme/ebookfs/internal/util/naming"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

// Layout is the single source of the naming convention, and ingest and move
// both lay books down through it. Only File.Path is set, relative to the
// library root; the Store resolves it when it touches the filesystem.
func (s *Store) Layout(authors []book.Author, title string, id int64, format book.Format) book.File {
	libPath := canonicalDir(authors, title, id)
	filename := bookFilename(authors, title, format)

	return book.File{
		Path:   filepath.Join(libPath, filename),
		Format: format,
	}
}

func bookFilename(authors []book.Author, title string, format book.Format) string {
	fatTitle := naming.ForFAT(title)
	ext := format.Extension()

	if len(authors) == 0 {
		return fitName(fatTitle, ext)
	}

	return fitName(fatTitle+" - "+naming.ForFAT(book.JoinAuthors(authors, book.AuthorSep)), ext)
}

func authorDirName(authors []book.Author) string {
	return fitName(naming.PathSafe(book.JoinAuthors(authors, book.AuthorSep)), "")
}

// Both components are made path-safe, since a '/' in a title or an author name
// would otherwise split one directory into two. bookFilename does its own,
// stricter pass for the file itself.
func canonicalDir(authors []book.Author, title string, id int64) string {
	return filepath.Join(authorDirName(authors), fitName(naming.PathSafe(title), fmt.Sprintf(" (%d)", id)))
}

// nameMax is Linux's NAME_MAX. A byte cap also satisfies FAT's 255 UTF-16
// units, since no character takes more units than UTF-8 bytes.
const nameMax = 255

// fitName cuts stem on a rune boundary so stem+suffix fits in nameMax bytes.
// An edit that lengthens a name past the cap would otherwise fail its rename
// after the book file is already rewritten, leaving the index stale until the
// next startup.
func fitName(stem, suffix string) string {
	room := nameMax - len(suffix)
	if len(stem) <= room {
		return stem + suffix
	}

	for !utf8.RuneStart(stem[room]) {
		room--
	}

	return strings.TrimRight(stem[:room], " .") + suffix
}

// IDFromPath reads the " (id)" suffix canonicalDir writes. Every layout this
// project has used shares that suffix, so an id is recoverable even from a book
// whose meta.toml will not parse.
//
// Absence is not an error. A hand-made directory need not carry an id, and the
// caller only uses one to avoid reissuing an id that may still be in use.
func IDFromPath(libraryPath string) (int64, bool) {
	base := filepath.Base(libraryPath)
	if !strings.HasSuffix(base, ")") {
		return 0, false
	}

	open := strings.LastIndex(base, " (")
	if open < 0 {
		return 0, false
	}

	id, err := strconv.ParseInt(base[open+2:len(base)-1], 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}

	return id, true
}
