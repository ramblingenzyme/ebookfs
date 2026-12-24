package store

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ramblingenzyme/ebookfs/internal/naming"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

// Layout is the single source of the naming convention, and ingest and move
// both lay books down through it. Only File.Path is set, relative to the
// library root; the Store resolves it when it touches the filesystem.
func (s *Store) Layout(f formats.Filing, id int64, format book.Format) book.File {
	return book.File{
		Path:   filepath.Join(groupDir(f), bookDir(f, id), bookFilename(f, format)),
		Format: format,
	}
}

// Every component follows FAT's rules, so the library copies whole onto the
// FAT media most USB sticks and SD cards carry.
func groupDir(f formats.Filing) string { return fitName(naming.ForFAT(f.Group), "") }

func bookDir(f formats.Filing, id int64) string {
	return fitName(naming.ForFAT(f.Name), fmt.Sprintf("%s (%d)", tail(f), id))
}

func bookFilename(f formats.Filing, format book.Format) string {
	name := naming.ForFAT(f.Name)
	if f.Credit != "" {
		name += " - " + naming.ForFAT(f.Credit)
	}

	return fitName(name, tail(f)+format.Extension())
}

func tail(f formats.Filing) string {
	if f.Tail == "" {
		return ""
	}

	return " " + naming.ForFAT(f.Tail)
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

// IDFromPath reads the " (id)" suffix bookDir writes. Every layout this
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
