# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0-beta6] - 2026-12-25

### Breaking changes

- **Changed:** **`EpubReader` is now `Reader`.** `Library.Content` and the hooks' `openFile` return it, `Book.EpubPath()` and `Book.EpubSize()` are now `Path()` and `Size()`, and a reader's errors match `library.ErrClosed` and `library.ErrNoCover` rather than the `pkg/epub` values.
- **Changed:** **`Hook.PreCommit` takes a second argument, `optional []Field`.** It lists the fields the book's format can write beyond the core ones, such as `library.FieldSortTitle`; setting an optional field not on the list fails the ingest, so check it first. `Library.OptionalFields` returns the same list for any format.
- **Changed:** **`Library.CreateIngest` takes the upload's file name.** A PDF with no title is titled with it; pass `""` when there is no name and such a PDF is refused.
- **Removed:** **`Author.ID`.** Authors are stored per book, as each book's file names them, so there is no author record to number. Identify an author by `Name`.
- **Removed:** **`library.ErrNotEpub`, `ErrContainer`, `ErrNoRootfile` and `ErrRootfileMissing`.** Ingest reports `ErrUnknownFormat` for an unrecognized file and `ErrInvalidBook` for a broken epub.
- **Removed:** **The `opf` file in each book's 9P directory.** The raw package document is gone from the namespace; run the `opf` command on the epub instead. The index schema version is bumped, so the first startup after upgrading reindexes.

### Added

- **PDF books.** Copy a PDF into `inbox/` and it is stored, edited, searched, served over OPDS and synced with KOReader as an epub is, its edits written into the PDF's own metadata; `library.FormatPDF` names the format. An encrypted PDF is refused.
- **CBZ comics.** Copy a CBZ into `inbox/` and it is stored, edited, searched, served over OPDS with its first page as the cover, and synced with KOReader, its edits written to a `ComicInfo.xml` that is added if it has none. `library.FormatCBZ` names the format, and a comic's pages, cover and `ComicInfo.xml` are readable and editable on their own in `pkg/cbz`.
- **`Book.Format()` and `library.Format`.** Each book reports its file format, such as `library.FormatEPUB`, and `Format.MediaType()` gives its media type; the first startup after upgrading reindexes.
- **Error sentinels in `pkg/epub` and `pkg/pdf`.** A refused edit wraps `ErrUneditable` when the file blocks it or `ErrInvalidValue` when the value cannot be written, and `pkg/epub` uses `ErrTooLarge` for an over-limit entry, so match them with `errors.Is` instead of the error text.
- **`IngestHandle.Discard`.** Abandons an upload started with `Library.CreateIngest` and removes its temporary file; it does nothing after `Ingest`, so it can be deferred.
- **Reading status constants.** `library.StatusUnread`, `StatusReading`, `StatusRead` and `StatusAbandoned` name the values `Book.Status()` returns and `Edits.Status` accepts.

### Changed

- A `title:` query in the 9P `search/` view ignores case in ASCII letters only, as the same query does elsewhere. Before, `title:émile` also found "Émile".
- An epub whose EPUB 3 series has no number takes calibre's `series_index` when calibre names the same series; before, it showed no series number.
- Copying a file into `inbox/` over 9P can take about half as long, since the server now takes a 128 KiB block and its header in one request rather than two.
- **Each book keeps its own author sort names.** A book reports the file-as its own file gives each author, so editing one book's `authors` file no longer writes another book's sort name into it.
- Editing the sort name of an author or title that an epub gives two `file-as` sort names keeps only the edited one. Before, the second was left as it was, though only the first was ever read.
- Files and directories of a book served over 9P carry the time the book was last modified and a version that rises each time it is edited. Before, they carried the server's start time and every file reported version 0, so a client that caches files had no signal for when to fetch them again.
- Library directory names follow FAT's rules, as book file names already did, so a library copies whole onto a USB stick or SD card; a forbidden character such as `:` or `?` becomes `-`, and existing directories are renamed on the first startup after upgrading. Names served over 9P are unchanged.
- **`log` records ingests and failed edits.** Each file copied into `inbox/` gets a line naming the id it was added under or the reason it was refused, and a failed metadata or cover edit gets one with the book's id, the file written and the error, since a mount reports success either way. These and `ctl` commands share the last 100 entries.
- **Tags and subjects keep their order.** A book's tags and subjects now come back in the order its file lists them rather than alphabetically, and editing no longer re-sorts them. The library-wide tag listing is still alphabetical.

### Fixed

- A 9P client that disconnects without closing its files no longer leaves them open on the server. An upload cut short this way is discarded, where before its partial file stayed in the inbox temp directory until the next restart.
- A book directory the server cannot read no longer stops the library from starting; it is logged and skipped, and the book returns once its directory is readable again.
- A book's `id` file and the root `help` file are read-only over 9P again. Writing to either used to change what it showed until the server restarted, and opening one with truncation emptied it.
- A library whose first index build was interrupted, by an error or a crash before it finished, no longer refuses to open with "table books already exists". The unfinished index is discarded and rebuilt.
- A PDF whose XMP title is split into several `x-default` entries, as the LaTeX hyperxmp package writes, now reports the first entry rather than the last.
- A write over 9P larger than a file's limit is now refused whole and keeps its old value, rather than being cut to the part that fit.
- `pkg/epub` opens two malformed epubs it used to refuse: one whose metadata is UTF-8 but labelled Latin-1 or Windows-1252, and one whose `container.xml` gives the package document the wrong media type.
- An epub whose main title follows a subtitle, marked with `title-type` "main", now reports the main title rather than whichever `dc:title` came first.
- An upload that failed partway, on a full or failing disk, no longer leaves its book file in the library where no reindex lists it. Ingest still reports the failure, and nothing of the book is left to show up or go missing later.
- Appending to `ctl` or `search/<id>/ctl` on a mount, as `echo "add-tag sf 1" >> ctl` does, runs the command. Before, it failed as an unknown command if another command had been written about a second earlier or less.
- **Books with very long titles or author lists.** Adding such a book, or editing one to a longer title, failed with "file name too long"; each directory and file name the library writes is now cut to 255 bytes, keeping the book id and extension.
- Editing a book over 9P no longer makes it briefly vanish for other clients; only an edit that renames the book or changes its grouping now moves it, and only in the listings it changes.
- Editing an epub field that holds an XML comment no longer leaves the old text behind, so setting the title to "New" reads back as "New" rather than "NewOld". The NCX title and authors had the same fault.
- Editing an epub or CBZ whose folder entries are compressed no longer fails with "zip: write to directory", a fault that refused and lost every edit to such a file. `pkg/epub` and `pkg/cbz` save these files too.
- **Duplicate titles over 9P.** When several books share a title, the one added first keeps the plain name and the others get their id after it, so a book titled like a numbered duplicate (a "Foo (3)" with two "Foo") no longer vanishes from `books/`.
- Going up from a book over 9P leads back to the listing you came through. Before, `..` from a book opened in `by-author/` or `by-tag/` could land in another listing, or in a search that had since closed.
- Interrupting a 9P request, as Ctrl-C on a mounted file does, no longer risks a later request on the same connection receiving the interrupted one's answer.
- Kobalt can sync a book that no device has synced before; the kosync server now reports no progress for it, rather than a blank reading position Kobalt refused as invalid.
- `pkg/epub` ignores package document and NCX elements from other namespaces, as its README already said it did; a look-alike element in a foreign namespace used to be read as the real one, giving a book a series or cover it does not have.
- `pkg/epub` reports a plain zip, such as a `.cbz`, as `ErrNotEpub` instead of `ErrContainer`.
- `pkg/pdf` follows a chain of up to 32 references, as its limit says. Before, a chain of exactly 32 failed to open with "references nested deeper than 32".
- `pkg/pdf` opens a PDF padded with null bytes after its final `%%EOF`. Before, opening it failed with "no startxref".
- `pkg/pdf` reports a cross-reference stream with an unsupported filter, such as `LZWDecode`, as `ErrNotPDF`, like every other unreadable file structure. Before, `errors.Is(err, pdf.ErrNotPDF)` was false for it.
- plan9port tools, such as `9p` and `9pfuse`, no longer fail at random with "newfid already in use" when they send several requests over one connection at once.
- `-reindex` (and `Library.Reindex`) now repairs a damaged or incomplete index by discarding it and rebuilding from the files, where before it failed until `.index.db` was deleted by hand.
- Renaming a directory or file in the 9P tree, or changing its mode, is now refused; before, it appeared to work until the next restart without changing any book's tags, so use `rename-tag` and the other `ctl` commands. An upload in `inbox/` still accepts a mode and length, so `cp -p` and `rsync --inplace` work.
- Reordering a book's authors now keeps each author's sort name, role, indentation and inter-author comments beside their name; before, those lines stayed in the old order and the moved names lost their indentation, though readers still paired them correctly by id.
- Saving metadata to an epub no longer makes the file readable only by its owner; it keeps its mode, as a PDF already did, where `pkg/epub` used to force 0600 on every rewrite.
- Stopping the server while a 9P client is connected no longer takes 10 seconds and exits with an error. It finishes the requests in progress and closes the connection.
- Two 9P clients connecting at the same moment could be given the same connection id, so a write one of them buffered could be committed as the other's. Each connection now keeps its own writes.

## [1.0.0-beta5] - 2026-12-05

### Added

- **OPDS catalog.** Reader apps can browse, search and download books from `/opds`, off unless `opds.enable` is set. The catalog is read-only. See [docs/security.md](./docs/security.md) before opening the port.

- **KOReader progress sync.** A kosync server at `/sync/`, off unless `kosync.enable` is set, that also updates each book's reading status. It serves the one account set by `kosync.username` and `kosync.password`, and refuses registration from KOReader. See [docs/kosync.md](./docs/kosync.md).

- **Publisher, rights, subjects and contributors.** Readable and writable through the filesystem, and shown in the OPDS catalog.

- **`identifiers` file in each book directory.** One `scheme=value` line per identifier.

- **Single-instance lock.** A second server opening the same library fails with `ErrLibraryLocked`, naming the process holding it.

- **Filesystem detection.** The server refuses to start on SMB/CIFS unless given `--allow-smb` (`library.WithAllowSMB()` for library callers), and the index now works on NFS.

- **`library.state_dir` config.** Puts the index on different storage from the books. Defaults to `library.root`.

- `pkg/epub`, a standalone package for reading and writing EPUB metadata.

- **Library API:** Added `Library.Get`, `Library.Authors`, `Library.Series`, `Library.Tags`, `library.WriteSidecarFile`, and ingest hooks through `Library.AddHook`.

### Fixed

- A crash no longer loses a write that ebookfs reported as done.

- **Identifiers are keyed by scheme**, such as `isbn` and `uuid`, instead of the XML id.

- A repeated tag, author, subject or contributor no longer stops the server starting.

- **An invalid value in a hand-edited `meta.toml` no longer stops the server starting.** That book is logged and left out of the library until the file is fixed.

- `ctl` opens with `error:` when every matched book failed.

- **Replacing a cover keeps percentage sizes** instead of overflowing a small screen.

- Reading a sidecar no longer recreates a deleted book directory.

- A rejected epub rewrite leaves the original file untouched.

### Changed

- **The first startup after upgrading reindexes the whole library.** The index schema changed for the new metadata fields and identifier keys.

- A frontend that fails to bind stops the whole process.

- `library` and `epub` moved under `pkg/`, and the 9P packages under `fs/` are now internal.

- **Breaking `pkg/library` API changes.** `Open` takes functional options, with `WithForceReindex()` replacing the `bool` argument. `Library` is a struct. `library.Config` no longer carries TOML tags, so map your own config onto it. The `model` package's public types moved into `library`. `Book` is immutable and exposes getters instead of fields, so re-fetch a book to see an edit.

- `library.inbox_temp` and the index default to paths under `library.root`.

- Unknown config keys log a warning.

- `Reindex` blocks edits, deletes and ingest until it finishes.

- Edits that leave an empty language, or a series index with no series, are refused.

- Ingest refuses a package document over 16 MiB.

### Removed

- **The `reader/` view and kepub conversion.** Use the OPDS catalog instead. Remove the `[reader]` config section, and delete the kepub cache directory. See [ADR 0028](./adrs/0028-remove-reader-view.md).

- **`ctl reindex`.** Use `--reindex` at startup.

## [1.0.0-beta4] - 2026-08-29

### Added

- **ctl id-specs accept search query syntax.** Every id-spec — the first argument to `add-tag`, `remove-tag`, `set-status`, `set-rating`, and `delete` — now takes the same `prefix:value` query language as the search view:
  ```
  add-tag classic author:"Isaac Asimov"+status:read
  set-status reading tag:favorites
  delete series:"Old Trilogy"
  ```
  Title matches in `ctl` are exact (not substring), so a mutating command can only reach the book the operator named. The `help` file documents the full syntax.
- **Query.Order, Query.Limit, Query.ExactTitles.** `Query` gains `Order` (sort by title, date added, date modified, rating, or pubdate), `Limit` (cap result count), and `ExactTitles` (exact match instead of substring, used by `ctl` to prevent accidental edits).
- **HasSeries and SeriesName helpers.** Simplify nil checks on series fields.
- **Calibre sort_title field support.** Can now read and write Calibre's sort_title metadata field.
- **NCX sync for author and title edits.** When editing author or title fields, the NCX (navigation control file) is now synchronized to keep the table of contents consistent.
- **Cover dimensions on edit.** Support for setting cover image dimensions when editing cover metadata.

### Changed

- **SeriesIndex is now a string.** The EPUB 3.3 spec allows decimal-separated levels like `"2.2.1"` for series positions; a float could not represent these. The schema column changed from `REAL` to `TEXT`, and the edit API changed from `*float64` to `*string`. Existing numeric values are preserved as-is.
- **Unified book lookup API.** `Library.Query(model.Filter)` is gone; `Library.Search(model.Query)` is the single API for finding books.
- **view_recent stays sorted.** The `recent/` view now keeps books sorted as they're added or modified, so taking the first N entries is O(N) instead of sorting the whole library on every read.
- **Docker config bind mount.** The `docker run` examples now specify `-v /path/to/config.toml:/etc/ebookfs/config.toml:ro` to bind mount the config file, and no longer suggest `latest` as a real default tag.
- **Epub package rewrite.** The epub parsing and editing layer was rewritten against blackbox tests generated from the EPUB 3.3 and OPF 2.0 specs. This improves spec compliance, fixes edge cases with encoded paths and namespace handling, and makes the edit path more robust.
- **Skip unnecessary epub writes.** The epub is only rewritten if the cover actually changed or the metadata edits change the OPF, avoiding unnecessary file modifications.

### Removed

- **Library.Query(model.Filter).** Replaced by `Library.Search(model.Query)`.
- **Query.Recent.** Replaced by `Query.Order`, which generalises "recent books" to any ordering.
- **epub.Book.** Code uses `model.Bib` directly, eliminating a redundant type.

### Fixed

- **sql.ErrNoRows no longer leaks out of the library package.** Internal lookup misses are handled before crossing the library boundary, so callers see clean errors.
- **Cover image detection fixed.** Cover images are now correctly detected and handled during edits.
- **DC prefix for title ensured.** Title elements now properly use the Dublin Core prefix.
- **Duplicate dc:title elements removed.** When setting a title, any other `<dc:title>` elements in the OPF are now removed, preventing duplicate titles.
- **Spec compliance fixes.** Fixed various spec gaps and incorrect/lossy sanitize handling in epub parsing.
- **Encoded rootfile paths.** Fixed handling of URL-encoded rootfile paths in the epub container.
- **File lookup consistency.** Parse and zip operations now handle file lookups the same way, eliminating inconsistencies.
- **Mimetype as first zip entry.** Added validation that mimetype is the first entry in the zip archive, as required by the EPUB spec.
