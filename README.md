# ebookfs

A self-hosted ebook library server that exposes your collection as a synthetic filesystem over the 9P protocol, a lightweight, network-transparent alternative to Calibre.

![basic demo](./assets/basic-demo.png)

## Quick Start

```bash
# Build
CGO_ENABLED=0 go build -trimpath -o ebookfs .

# Run
./ebookfs --config configs/config.example.toml

# Mount (on a client machine, via 9pfuse. Other 9p clients may work but only 9pfuse has been tested)
9pfuse tcp!<server-ip>!5640 /mnt/ebookfs

# Browse
ls /mnt/ebookfs/books/
ls /mnt/ebookfs/by-author/
ls /mnt/ebookfs/by-series/

# Ingest a book
cp some-book.epub /mnt/ebookfs/inbox/

# Edit metadata
echo "reading" > /mnt/ebookfs/books/"A Title"/status
echo "4" > /mnt/ebookfs/books/"A Title"/rating

# Search
cat /mnt/ebookfs/search/clone      # allocates a handle, e.g. "0"
echo "author:tolkien+tag:fantasy" > /mnt/ebookfs/search/0/ctl
ls /mnt/ebookfs/search/0/results/

# Bulk operations via the root control file
echo "add-tag favourite author:tolkien" > /mnt/ebookfs/ctl
cat /mnt/ebookfs/ctl               # last command's result
cat /mnt/ebookfs/log               # recent commands, ingests and failed edits
cat /mnt/ebookfs/help              # full command reference

# Unmount
sudo umount /mnt/ebookfs
```

## Features

- **9P is the only write path**: everything below is reachable by mounting the server
- **Metadata as files**: read/write title, authors, series, publisher, rights, subjects, contributors, tags, status, rating, cover via the filesystem
- **Synthetic inbox**: `cp` an epub, PDF or CBZ into `inbox/`; the server parses, validates, and files it atomically on close
- **Live search**: Plan 9 clone-style API under `search/`: allocate a handle, write a query (`title:`, `author:`, `tag:`, `series:`, `subject:`, `publisher:`, `language:`, `status:`, `id:`, combinable with `+`), read live results back
- **Bulk operations via `ctl`**: a root control file for renaming/merging authors, tags, and series, and for tagging or setting status/rating across many books at once, without a round-trip per book. `log` keeps a timestamped history of commands and `inbox/` ingests with their results, including why a file was refused, and of edits that failed; `help` documents every command
- **OPDS catalog**: an optional read-only OPDS 1.2 / 2.0 feed at `/opds`, off by default, for ebook reader apps that browse, search and download over HTTP
- **KOReader progress sync**: optional kosync-compatible server at `/sync/` for syncing reading progress with KOReader devices. Pre-provisioned credentials only (no registration), with reading status updated at configurable progress thresholds. See [docs/kosync.md](./docs/kosync.md)
- **Zero runtime deps**: single static binary, clean ARM cross-compile, ~15 MB Docker image

## Limitations
- Only epub, PDF and CBZ, no mobi or CBR
- An encrypted PDF is refused, and so is a signed one with no title. PDF covers are not supported
- A CBZ's cover is its first page and cannot be replaced
- No DRM removal
- No authentication or transport encryption. See [docs/security.md](./docs/security.md) before exposing the server beyond a trusted network
- Kosync supports one pre-provisioned account only; multi-user sync is not planned
- Renaming an author does not carry third-party refinements (e.g. Calibre's alternate-script) over to the new name. Adding, removing and reordering authors keep them

See `ptah ls` for what's outstanding, and [docs/namespace.md](./docs/namespace.md) for the served tree.

## Install

```bash
# From source
CGO_ENABLED=0 go build -trimpath -o ebookfs .

# Docker (prebuilt image from GHCR)
docker run -p 5640:5640 \
  -v /path/to/library:/var/lib/ebookfs/library \
  -v /path/to/config.toml:/etc/ebookfs/config.toml:ro \
  ghcr.io/ramblingenzyme/ebookfs:<latest|vX...>
# Docker (build locally)
docker build -f build/Dockerfile -t ebookfs .
docker run -p 5640:5640 \
  -v /path/to/library:/var/lib/ebookfs/library \
  -v /path/to/config.toml:/etc/ebookfs/config.toml:ro \
  ebookfs
```

See `configs/config.example.toml` for all options.

## Development

```bash
go test ./...
golangci-lint run
golangci-lint run --fix   # applies the formatters and wsl
CGO_ENABLED=0 go build -trimpath .
```

CI runs golangci-lint v2.15.0 with the config in `.golangci.yml`. Older
releases cannot read Go 1.27 export data and crash or report a typecheck error.

A pre-commit hook fixes and lints the staged Go files. It needs
[lefthook](https://lefthook.dev) and golangci-lint on `PATH`:

```bash
go install github.com/evilmartians/lefthook/v2@v2.2.3
lefthook install
```

## License

MIT
