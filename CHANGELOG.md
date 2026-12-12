# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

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

- **The `reader/` view and kepub conversion.** Use the OPDS catalog instead. Remove the `[reader]` config section, and delete the kepub cache directory. See ADR-001.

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
- **store.Update.** A dedicated method for updating a book's files, separate from `Ingest`.
- **HasSeries and SeriesName helpers.** Simplify nil checks on series fields.
- **Calibre sort_title field support.** Can now read and write Calibre's sort_title metadata field.
- **NCX sync for author and title edits.** When editing author or title fields, the NCX (navigation control file) is now synchronized to keep the table of contents consistent.
- **Cover dimensions on edit.** Support for setting cover image dimensions when editing cover metadata.
- **Slot abstraction for etree updates.** Field setters now use a slot abstraction that pushes etree updates out of individual field handlers, making the edit path more uniform.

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
- **Dead code.** Simplifications across the codebase, including unused filters, redundant conversions, and obsolete comments.

### Fixed

- **sql.ErrNoRows no longer leaks out of the library package.** Internal lookup misses are handled before crossing the library boundary, so callers see clean errors.
- **Removed unneeded in-memory filters from renameTag and renameSeries.** These commands now rely on the database query to return only matching books, avoiding redundant filtering.
- **Cover image detection fixed.** Cover images are now correctly detected and handled during edits.
- **DC prefix for title ensured.** Title elements now properly use the Dublin Core prefix.
- **Duplicate dc:title elements removed.** When setting a title, any other `<dc:title>` elements in the OPF are now removed, preventing duplicate titles.
- **Spec compliance fixes.** Fixed various spec gaps and incorrect/lossy sanitize handling in epub parsing.
- **Encoded rootfile paths.** Fixed handling of URL-encoded rootfile paths in the epub container.
- **File lookup consistency.** Parse and zip operations now handle file lookups the same way, eliminating inconsistencies.
- **Mimetype as first zip entry.** Added validation that mimetype is the first entry in the zip archive, as required by the EPUB spec.
