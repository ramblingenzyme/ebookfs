# Agent notes

## Where things live

- `main.go` — entry point
- `cmd/` — standalone tools: `opf`
- `internal/` — app code: `atomicfs`, `config`, `frontend`, `fs`, `identifier`, `kosync`, `naming`, `opds`, `sliceutil`, `testing` (shared test helpers), `xml`
- `pkg/epub/` — public EPUB parsing library (`README.md`); `internal/` holds `content`, `ncx`, `ocf`, `opf`, `xml`
- `pkg/pdf/` — public PDF metadata library (`README.md`); `internal/` holds `cos` (objects, filters, text strings), `xref` (file structure, incremental updates), `xmp`
- `pkg/library/` — library management (config, concurrency); `internal/` holds `book` (+ `edits`), `epub`, `formats`, `fsutil`, `index`, `store`
- `docs/` — `adding-a-field.md`, `deployment.md`, `kosync.md`, `namespace.md`, `security.md`
- `adrs/` — architecture decision records
- `config.toml` — runtime config; `configs/config.example.toml` is the template
- `tasks.rec` — task database managed by `ptah`; never edit directly
- `changes/` — unreleased changelog entries managed by `thoth`
- `scripts/`, `build/` (Dockerfile) — support material

## Comments

### Keep each comment on its declaration

A comment above a declaration is its doc comment. After any edit, check that
none were left behind, duplicated, stacked, detached by a blank line,
displaced by an inserted declaration, made stale, or left naming something
since renamed. After a move, split or rename, check both ends. Three checks
are mechanical:

  - a comment block directly under another is stacked;
  - `grep -c '^\s*//$'` before and after catches a re-wrap that ate paragraph
    breaks;
  - every identifier a comment names should still resolve.

### Paragraph breaks

A comment carrying more than one fact keeps its `//` separator lines. Apply
the delete test per paragraph, and cut a paragraph's separator with it. A
script that joins a block to re-wrap it drops every separator and still
passes gofmt, vet and the tests. Rewrite one block at a time, or treat each
paragraph as its own unit.

### Whether a comment should exist

Default to none. Keep a comment only if you can name the mistake a reader would
make without it. "A reader might wonder" is not a mistake. When unsure, delete.

Run that test before rewording. Rewording a comment that fails it only
shortens it. One pass over internal/testing/util took 38 comment lines to 23
by rewording, and to 9 by applying the test first.

A surviving comment may hold an invariant, a unit or format, what the zero
value means, which side sets a thing, result or call order, concurrency
safety, a spec reference, or a choice between equally plausible options. This
is not a checklist. Every function has a call order, and that alone is no
reason to comment.

Not for history, conventions stated in this file, or where the code lives.
The one exception: a regression test may name the defect it guards.

Templates write empty comments. `// Name does X` and "…rather than X, which
would Y" are always available, so reach for a form only after the comment has
passed the test. Open a doc comment on its identifier. Keep field comments to
one line. Put reasoning that spans packages in `adrs/` and point to
it.

Test functions skip the name, since it sits on the next line. Open on the
fact:

	// The inverse of canonicalDir's " (id)" suffix.

Test helpers rarely keep a doc. Keep one only for a fact from outside the
body, such as an import rule or the spec clause a fixture satisfies.

### Say it once

A rationale lives in the function that enforces it, and other sites point
there ("package ncx says why"). A one-line pass-through points at the doc of
whatever it delegates to rather than copying it.

### Cite, don't paraphrase

Name the section (`§5.5.3.1.2`, `D.3.7`, `OPF 2.0 §2.6`) and quote at most
one clause, only where the exact wording is what the code turns on. In spec
tests, never cut the section number or the quote. Where a test asserts more
than the spec requires, say which half is ours.

### How a comment reads

  - Present tense, third person or imperative. No "I", rarely "we".
  - Active voice, with the actor as subject and its verb beside it.
  - One idea per sentence. An em dash, a colon or a third comma usually marks
    two sentences.
  - Name the concrete consequence, not the importance: "forces a full reindex
    on every startup", not "this matters".
  - Back a magnitude claim with a number, or cut it.
  - Plain connectives: also, though, but, since, so.
  - No "not X, but Y", no mirrored "one … the other".
  - No hedging, "note that", "simply", or decayed words like robust, seamless
    or leverage.
  - No recaps, aphorisms, or closing flourishes.
  - Wrap at 80 columns. One line of a paragraph may run to 100 if that saves
    a line. Never split a citation such as `OPF 2.0 §2.2.2` across lines.

Turn history into a standing property:

	// Nothing in CI builds that tag, which is how it sat uncompilable for
	// four commits after library.Open changed shape.

	// Nothing in CI builds this tag, so a change to library.Open breaks
	// this file without failing any build.

## Test files

Test from the outside first: 9P, OPDS and kosync through the binary in
main_test.go, and each package through its exported API.

  - `foo_test.go`, named for the package, is black-box (`package foo_test`)
    and covers the contract other packages rely on.
  - A white-box file (`package foo`) is named for the source file it tests,
    and exists only for logic the package boundary cannot reach cheaply.
    White-box tests of `foo.go` go in `foo_internal_test.go`, since
    `foo_test.go` is the black-box file.
  - A concern that cuts across source files gets its own black-box file named
    for it: `spec_test.go`, `malformed_test.go`, `faults_test.go`,
    `concurrency_test.go`. Never name a file for how its tests were found.
  - `helpers_test.go` holds a package's shared helpers and no tests. Helpers
    that several packages use go in a package under `internal/testing/`.
    `scripts/loc` counts both as scaffolding, apart from the tests.

## Changelog

`thoth prime` gives the workflow. The audience is anyone who runs the binary,
mounts over 9P, browses the OPDS catalog, or imports `pkg/library`, `pkg/epub`
or `pkg/pdf`.

  - A fix names the symptom the user saw.
  - One paragraph per entry. The mechanism may appear if it changes what the
    reader observes (a lock, a timeout, an fsync boundary). Otherwise the
    "how" belongs in an ADR or code comments.
  - Leave out repo layout trivia, such as a Dockerfile's path, and internal
    convenience functions no caller outside the package uses.

## Working

Run `ptah prime` before starting work.
Run `ra prime` before starting work.
Run `thoth prime` before starting work.

  - **Before compressing:** check whether a premature abstraction should be
    undone first. A method that reads one field of its receiver usually wants
    to be a free function taking that value.
  - **Before calling something a bug:** grep adrs/. Several
    decisions choose strictness over availability and look like defects. If a
    decision covers it, honour it or raise the conflict and ask. Improving the
    diagnostics of a deliberate failure is usually welcome.
  - **Before calling library API dead:** pkg/library is a feature-complete
    abstraction, so its exported API is disconnected from usage. An exported
    method with no caller outside tests is intended, not dead. Give it a
    contract test in its package's black-box file.
  - **Before adding to pkg/:** pkg/epub, pkg/pdf and pkg/library are
    standalone public libraries, with users who have never heard of ebookfs.
    None grows API or behaviour to serve an ebookfs need. Ask whether a user of
    the package alone would want the change as written. If not, the rule
    belongs in the layer that consumes the package: pkg/library/internal/epub
    for the epub format, and internal/ for the library. Importing a domain-free
    utility such as internal/atomicfs is fine, since it carries no ebookfs
    concept into any of them.
  - **Before adding a book field or query filter:** follow
    docs/adding-a-field.md. Several of the places a field must be added fail
    silently when missed.
  - **Planning:** keep task titles and descriptions at the design level.
    No file:line references and no internal Go symbols. Public names (9P paths,
    config fields, a proposed interface) are fine.
