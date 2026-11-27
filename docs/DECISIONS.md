# Decisions log

The bigger design choices behind ebookfs, with the alternatives that were
rejected and why. Numbers are cited from code comments and never change: a
superseded decision is struck through and kept, not removed.

## 1. No Calibre app, no Calibre-Web

Calibre-Web still needs Calibre's own runtime and database underneath, so it
doesn't remove the dependency, it only hides it behind a web UI. ebookfs
doesn't use any Calibre tooling at runtime.

## 2. Filesystem as source of truth, SQLite as a derived index

Keeps memory and disk I/O low on small hardware: nothing needs to be rebuilt in
memory on a cold start. It also means the library survives ebookfs being
retired: the files are the real data, the index is just a cache.

## 3. Directory layout: group by author display name

Books live under `Author/Title (id)/` (or `Alice & Bob/Title (id)/` for
co-authored books), using the author's display name rather than a "sort name."
This differs from Calibre, which sorts folders by `Author, Sort/Title (id)/`.
Epubs rarely carry the extra "sort name" metadata Calibre needs for that, and
there's no reliable way to guess it. The `by-author/` view groups by display
name too, for the same reason. Every epub stays self-describing, so any tool,
including Calibre, can re-import the files with full metadata intact; only the
extra bits ebookfs tracks (status, rating, tags, ids) live outside the epub and
would need to be carried over separately.

## 4. 9P is the only protocol for reading and writing the library (V1)

Keeps the client/server contract small and language-agnostic: anything that can
mount a 9P filesystem can use the library. There's no HTTP or gRPC API for
adding, editing, or deleting books yet. *(The OPDS catalog added since serves reads
only, by nature of the protocol, so 9P remains the only write path. An HTTP API
frontend is planned (see tasks.rec) that will end that exclusivity.)*

## 5. Go, single static binary

Go has solid 9P libraries and cross-compiles cleanly to ARM with
`CGO_ENABLED=0`, which matters for running on small home-server hardware.

## 6. ~~Sync to e-readers via USB/rsync, not cloud sync~~ (superseded by ADR-001)

Keeps every part of the pipeline self-hosted, with no dependency on a
third-party sync service. The `reader/` view is just a folder to rsync or copy
from. Getting the files onto the device is up to the client.

## 7. No built-in "browse and download from the device" feature for Kobo

This solves a problem ("I'm out and want a book on my e-reader") that doesn't
come up often enough to justify a second, always-on network interface running on
the device itself.

## 8. Parse and write epub files directly, without shelling out to Calibre

Reading and editing an epub's internal metadata (a small XML file inside a zip)
is a well-understood, self-contained problem, so ebookfs implements it directly
rather than depending on Calibre's `ebook-meta` tool. This keeps the binary
self-contained with no external tools required at runtime, and the edits are
done carefully enough to preserve the epub's original structure.

## 9. `modernc.org/sqlite` instead of `mattn/go-sqlite3`

A pure-Go SQLite driver, so no C compiler is needed and cross-compiling to ARM
stays simple.

## 10. Forked `knusbaum/go9p` for the 9P server

Its API is simpler to build a synthetic filesystem on top of than the
alternatives. The fork (`ramblingenzyme/go9p`) is imported directly in
`go.mod` as `v0.25.1`, and carries a couple of small fixes on top of
upstream.

## 11. Each book gets its own directory of individual files

Matches how Plan 9 filesystems are usually designed, and makes editing "first
class". Any text editor can open `title` or `rating` and save changes, no
special client needed.

## 12. A `ctl` file at the root handles bulk operations (rename an author everywhere, merge tags, etc.)

Avoids needing dozens of round-trips over 9P for operations that touch many
books at once. Write a command, read back the result, a common Plan 9 pattern.

## 13. The epub's own internal metadata is the source of truth; `meta.toml` only stores what doesn't belong there

Every e-reader, including the Kobo, reads metadata from inside the epub, so an
edit has to update the real file, not a sidecar next to it. Calibre instead
keeps a separate `metadata.opf` file and only writes it into the epub on export,
so the epub itself can go stale between edits and exports. ebookfs accepts the
extra cost of rewriting the epub on every metadata edit so that the file you'd
get from `cp` or `rsync` is always accurate. `meta.toml` only holds what
genuinely has nowhere else to live: the internal id, reading status, rating, and
custom tags.

## 14. Duplicate ids found during a reindex are a hard error, never auto-renumbered

A duplicate id almost always means something went wrong outside ebookfs (a
restored backup, a manual copy). Silently renaming it out of the way could break
anything that already refers to that book by id. Better to stop and let the
user sort it out.

## 15. `inbox/` only exists as a virtual 9P folder, not a real directory on disk

Closing the file you wrote is the clear moment the write is considered finished,
so there's no need to watch the filesystem for changes or worry about
half-written files being picked up early. Any error ingesting the book is
reported straight back to whoever wrote the file.

## 16. The server also mounts its own 9P share back onto itself

Lets local tools and scripts drop a file straight into `inbox/` like any other
folder, without needing to speak 9P themselves, while everything still goes
through the same 9P code path underneath. See `docs/deployment.md`.

## 17. ~~Rebuild the index from disk on every startup~~ (superseded by #22)

Simple and safe: since the index is just a cache of the filesystem, throwing it
away and rebuilding it every time guarantees it can never drift. Fine at
realistic library sizes, but doesn't scale indefinitely.

## 18. One file per metadata field, instead of a single combined file

Fits the "one file, one value" convention the rest of the filesystem follows,
avoids parsing a config file format on every write, and each field only needs a
few lines of setup. An earlier design used one combined file for all fields; it
added complexity without a real benefit.

## 19. ~~Built-in conversion to Kobo's KEPUB format~~ (superseded by ADR-001)

Native KEPUB avoids doing the conversion on the device itself and fixes some
formatting quirks Kobo devices have with plain epub. Conversions are cached on
disk so the same book isn't re-converted on every sync. The `reader/` view can
serve either the original epub or the converted version, depending on config.

## 20. Structured logging via Go's `log/slog`

Started with the basic `log` package since logging wasn't a priority early on;
moved to `slog` once configurable log levels and JSON output were needed. The
switch was mechanical, as expected.

## 21. Editing a list field (authors, tags) respects how the client opened the file

Some 9P clients signal "truncate on open" (like a shell's `>` redirect) and some
don't. ebookfs honours that signal when it's given, and falls back to starting
from the current value otherwise, so both "replace the whole list" and "append
to it" behave the way you'd expect from a normal file.

## 22. Only reindex on startup when the disk and the index actually disagree

Supersedes #17. A full reindex re-parses every epub, so its cost grows with the
size of the library, though the situation it protects against (something changing
the files outside of ebookfs) is rare. Startup now just checks each book's size,
modified time, and filename against what the index has on record; if everything
matches, nothing is re-parsed. Anything that doesn't match still triggers the
same full rebuild as before, so the safety guarantee from #17 is unchanged;
it's just cheaper to confirm nothing needs to happen.

## 23. Refuse to edit a signed epub, without checking what the signature covers

`META-INF/signatures.xml` (§4.2.6.3.6) holds signatures naming by URL the files
they cover, and there is no key here to re-sign with, so any rewrite of the OPF,
the NCX, the cover image or the cover page may silently invalidate one.

The precise check parses the `Signature` elements and refuses only when a
replaced entry is covered. That means committing to xmldsig detail this codebase
would otherwise never have an opinion about: references live in both
`SignedInfo` and `Object/Manifest`, and transforms change what is covered.

Refusing on the file's mere presence over-refuses rather than under-detects, and
costs an edit only on a book that will not turn up. A signed epub comes from
institutional distribution, where it is DRM-encrypted too and already refused.
Reading a signed book is unaffected. Revisit if a real book is ever refused for
nothing.

## 24. Identifiers are keyed by scheme, with the XML id only as a fallback

A `dc:identifier`'s XML id is a document-local handle chosen by whoever produced
the file (`pub-id`, `BookId`, `uuid_id`) and says nothing about what the value
is. Keying by it left the index's `scheme` column meaningless, with books filed
under `pub-id` where they belonged under `isbn`.

The scheme is derived instead from wherever the file states it. Each EPUB
version has its own place to say it, and failing those the value's own `urn:`
namespace, which is as explicit as any attribute.

The id stays the last resort because dropping an identifier nothing can name
would lose data, and an id at least tells two unnamed ones apart where a shared
bucket would not. An element carrying no id either is keyed `unknown`, numbered
`unknown-2` onwards so the second is not lost to the first. Only one value fits
per scheme (`UNIQUE (book_id, scheme)`), and the first in document order wins.

No migration was needed: the index is derived from the filesystem (#2), so
bumping the schema version re-derives every row from the epubs themselves.

## 25. The epub file format is a public package; the library's model stays out of it

Reading and writing an epub's metadata is general-purpose work. It round-trips
foreign metadata, honours the §5.5.5 modification stamp, handles the EPUB 2/3
split, and refuses signed and encrypted files. None of that needs to know what a
reading status is, though it had come to anyway: `opf` and `ncx` built a
`book.Bib` and took an `edits.Edits`, a struct carrying `Status`, `Rating` and
`Tags`, three fields no EPUB file holds.

`pkg/epub` now imports nothing of ebookfs's model and reports what the file
says, with nothing rejected and nothing defaulted. A domain-free utility, such
as atomic file writes, is fine to import, since it carries no library concept
into the format. `pkg/library/internal/epub` translates,
and holds the rules that are ebookfs's rather than the format's: a book needs a
title and authors to be filed, a malformed series position still displays as
`1`, a retitled book drops its stale sort title.

The public API is exported struct fields and a `Save` that writes only what
moved, rather than the bulk `Edits` the library uses. "Not mentioned" becomes
"unchanged since Open", which deletes the pointer-per-field encoding and
computes the NCX sync flag instead of tracking it.

The alternative was to leave it internal and merely swap the type names, which
would have fixed the imports without answering the module-extraction question
about what should be importable (see tasks.rec).

Two costs were taken deliberately. A `v1.0.0` tag binds a second package, and
re-asserting a value the file already carries no longer repairs the document, so
an edit that changes nothing now changes nothing at all.

## 26. A frontend that stops serving takes the whole process down

Every frontend runs under one startup path that starts them together, waits,
and stops them together. The first one to return from serving ends the wait:
the rest are shut down against a shared deadline and the process exits
non-zero, whether the cause was a port already bound, a listener dying, or a
server returning cleanly for no stated reason.

The alternative was what the OPDS listener did when it landed, which was to log
the bind failure and leave 9P serving. A process answering 9P with its catalog
port refusing connections looks healthy to init, to a supervisor watching the
main PID, and to anyone reading `systemctl status`. The failure surfaces days
later when a reader app cannot refresh, by which time the one log line
explaining it has rotated away.

Ranking the frontends instead, with 9P essential and the catalog optional, was
rejected for the same reason. It only moves the question to which
half-functioning process is acceptable, and that answer changes every time a
frontend is added.

The cost is that a mistyped catalog port now takes the 9P mount down with it,
where before the mount kept working. Recovery is unchanged: fix the config and
restart. A supervisor turns the exit into a restart loop, which shows up the
first time anyone looks. Shutdown is bounded by the same deadline as the drain,
so a listener that will not return delays the exit by seconds rather than
holding it open.

## 27. Repeatable Dublin Core elements are read as single-valued

The EPUB spec allows some Dublin Core elements to repeat: description, language, publisher, and rights are all marked as "Repeatable" in §5.5.3.2.1. This package reads only the first non-empty element and writes to the primary element, leaving extras untouched.

The alternative was to model them as slices, matching the spec's allowance for repetition. That would handle edge cases like co-publishers or multi-language descriptions, but those are rare in personal libraries. Most books have one description, one language, one publisher, and one rights statement. Treating them as single-valued matches the practical reality and keeps the data model simple.

The cost is that a book with multiple publishers would only show the first one. If that becomes a real problem, the fields can be promoted to slices without breaking the file format: the reconciliation logic would match subjects, preserving extras rather than leaving them untouched.

This decision applies to description, language, publisher, and rights. Other repeatable fields (title, authors, subjects, contributors) are genuinely multi-valued and are handled as slices.

## 28. Book ids are never reused

`.last-id` beside the books records the highest id ever issued. The index's
auto-increment sequence is lost when the index is rebuilt, and a rebuild
seeds it from the ids still on disk. Without the floor, deleting the newest
book and reindexing would hand its id to the next ingest. The file is the
one piece of state the index cannot derive from the epubs (#2): a backup
that drops it silently breaks the guarantee.

## 29. PDF metadata is saved as an incremental update, not a rewrite

`pkg/pdf` saves by appending the changed objects and a new cross-reference
section to the end of the file (ISO 32000-2 §7.5.6), so every byte of the
original survives. This matches what `pkg/epub` guarantees by copying
untouched entries, and it is cheaper: a metadata edit to a 300 MB scan writes a
few kilobytes after the copy, and no page content is ever parsed.

A full rewrite would shed the dead revisions and could compact the file, but
it means parsing and re-serializing every object. Any object the writer
misunderstood, a font or an image, is then silently damaged. An update risks
only the objects it writes, which `Save` reads back before renaming into
place.

The costs are a file that grows by one small revision per save, and a refusal
to edit a file whose cross-reference data is broken. Appending to that would
carry the damage forward, so it is an error rather than repaired.

## 30. PDF metadata is read from XMP unless the information dictionary is newer, and Save makes both agree

A PDF keeps metadata in its document information dictionary and in its XMP
packet. §14.3.4 leaves conflicts to the reader. `pkg/pdf` prefers XMP, which
PDF 2.0 makes the primary store. The exception is a dictionary whose
`ModDate` is later than the packet's `MetadataDate`, the mark of a tool
that knew only the dictionary and left the packet stale.

That rule makes the dates part of the data. `Save` sets both to the same
instant, which hands XMP back the win. So `Save` writes every field to each
store that disagrees with the book, not only the fields that changed.
Otherwise a stale XMP title would replace the newer dictionary title after an
unrelated edit. This departs from #25's "writes only what moved", but only
in which store a value is written to, never in the value. A save with
nothing changed still writes nothing.

The dictionary's `Author` is one string with no defined separator, so it is
read as a single author and never split. Several authors are joined with
`; ` when written, as Acrobat does.

## 31. Refuse to edit a signed or certified PDF

An incremental update leaves a signature's signed bytes intact, so the
signature still verifies. But validators then report the document as
modified after signing, and a certification (catalog `Perms`) can forbid the
change outright. As with #23, the check is presence (`SigFlags`, `Perms`),
not an analysis of what each signature permits. That over-refuses a book
that will not turn up in a personal library. Reading is unaffected.

Encrypted PDFs are refused at `Open` rather than at `Save`. Without the key
their dictionary strings are ciphertext, and reporting those as a title
would be worse than reporting nothing.

## 32. PDF series, sort title and author sort use calibre's XMP namespace

A PDF has no standard property for a series, a sort title or an author's
sort name. ebookfs replaces calibre (#1), so the libraries arriving here are
calibre's, and calibre writes `calibre:series` (with the position in a
`calibreSI:series_index` qualifier), `calibre:title_sort` and
`calibre:author_sort` into every PDF it edits. `pkg/pdf` reads and writes
those, so the file stays the source of truth (#13) rather than pushing a
PDF's series into `meta.toml`, and calibre reads back what ebookfs writes.
`pkg/epub` already relies on calibre's convention the same way for EPUB 2.

calibre's author sort is one string for all the authors, such as
`Pratchett, Terry & Kidby, Paul`. `pkg/pdf` reports it as that one string,
since nothing in the file says how to split it. Splitting it into per-author
sort names, if the names line up, is the library's rule, not the format's.

The alternatives were PRISM, which has no series property in common use, and
a namespace of our own, which no other tool would read.

