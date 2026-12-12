---
bump: minor
---
**`opf` command.** `cmd/opf` prints an epub's raw package document (the OPF) to stdout, for piping into `xmllint` or reading directly. It takes one epub path and touches no library or config, building only on `pkg/epub`. A dev/operator tool, not shipped in the Docker image.
