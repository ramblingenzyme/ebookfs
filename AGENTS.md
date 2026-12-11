# Agent notes

## Where things live

- `main.go` — entry point
- `internal/` — app code: `atomicfs`, `book` (+ `edits`), `config`, `frontend`, `fs`, `identifier`, `kosync`, `opds`, `testing` (shared test helpers), `util`, `xml`
- `pkg/epub/` — public EPUB parsing library (`README.md`); `internal/` holds `content`, `ncx`, `ocf`, `opf`, `xml`
- `pkg/pdf/` — public PDF metadata library (`README.md`); `internal/` holds `cos` (objects, filters, text strings), `xref` (file structure, incremental updates), `xmp`
- `pkg/library/` — library management (config, concurrency); `internal/` holds `drift`, `epub`, `formats`, `fsutil`, `index`, `pdf`, `reconcile`, `store`
- `docs/` — `adding-a-field.md`, `deployment.md`, `kosync.md`, `namespace.md`, `security.md`
- `adrs/` — architecture decision records
- `config.toml` — runtime config; `configs/config.example.toml` is the template
- `tasks.rec` — task database managed by `ptah`; never edit directly
- `scripts/`, `testdata/`, `build/` (Dockerfile) — support material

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

  - `foo_test.go` tests `foo.go` and is white-box (`package foo`).
  - `foo_ext_test.go` is black-box (`package foo_test`) and covers the contract
    other packages rely on.
  - Tests spanning several source files go in `_scenario_test.go`, with a
    header saying what they pin. Never name a test file for a quality or a
    feature.
  - `helpers_test.go` and `helpers_ext_test.go` hold shared helpers and no
    tests. The package rule still applies.

## Changelog

The audience is anyone who runs the binary, mounts over 9P, browses the OPDS
catalog, or imports `pkg/library` or `pkg/epub`.

Goes in:

  - New capabilities a user can observe or invoke.
  - Behavior changes, including fixes (name the symptom the user saw).
  - Breaking changes to the public API or config keys.
  - Removed features that previously served users.

Stays out:

  - Internal restructuring with no behavior change (extracting a helper
    package, moving code between packages without changing what a consumer
    imports).
  - Implementation mechanism when the observable result already says it. The
    "how" belongs in an ADR or code comments.
  - Repo layout trivia (a Dockerfile's path, where test helpers moved).
  - Internal convenience functions no caller outside the package uses.

One paragraph per entry. State what changed for the reader. The mechanism
may appear if it changes what they expect to observe (a lock, a timeout,
an fsync boundary). Details that only help someone debugging or extending
the code don't belong here.

## Working

Run `ptah prime` before starting work.
Run `ra prime` before starting work.

  - **Before compressing:** check whether a premature abstraction should be
    undone first. A method that reads one field of its receiver usually wants
    to be a free function taking that value.
  - **Before calling something a bug:** grep adrs/. Several
    decisions choose strictness over availability and look like defects. If a
    decision covers it, honour it or raise the conflict and ask. Improving the
    diagnostics of a deliberate failure is usually welcome.
  - **Before calling library API dead:** pkg/library is a feature-complete
    abstraction, so its exported API is disconnected from usage. An exported
    method with no caller outside tests is intended, not dead. Its
    `_ext_test.go` is its only consumer, so give it a contract test there.
  - **Before adding to pkg/:** pkg/epub, pkg/pdf and pkg/library are
    standalone public libraries, with users who have never heard of ebookfs.
    None grows API or behaviour to serve an ebookfs need. Ask whether a user of
    the package alone would want the change as written. If not, the rule
    belongs in the layer that consumes the package: pkg/library/internal/epub
    or pkg/library/internal/pdf for the format, and internal/ for the
    library. Importing a domain-free utility such as internal/atomicfs is
    fine, since it carries no ebookfs concept into any of them.
  - **Before adding a book field or query filter:** follow
    docs/adding-a-field.md. Several of the places a field must be added fail
    silently when missed.
  - **Planning:** keep task titles and descriptions at the design level.
    No file:line references and no internal Go symbols. Public names (9P paths,
    config fields, a proposed interface) are fine.
