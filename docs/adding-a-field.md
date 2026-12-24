# Adding a field

A book field crosses every layer, from the OPF to a 9P file, and several of
the places it must be added fail silently when missed. This is the list, in
the order the data flows. Subjects (multi-valued) and publisher
(single-valued) are the worked examples to copy.

## A format's own field

A value only one format holds, such as a comic's volume, needs no change to the
library or the index. The format names it in `OptionalFields`, fills it in `Bib.Fields`
in `Parse`, and applies it from `Edits.Fields` in `Rewrite`. The name may not be
one the index already uses (`bookFields` in `fields.go`). To make it a 9P file,
give it a `field` like `volumeField` (`internal/fs/book/fields.go`), and add it in
`NewBookDir` for that format alone.

## A book metadata field

### The epub format: `pkg/epub`

`pkg/epub` is a standalone library (see AGENTS.md), so the field goes here only
as the file states it, with no ebookfs rule attached.

1. **Expose it on `epub.Metadata`** (`epub.go`), and clone it in
   `Metadata.clone` if it holds a slice or pointer. A slice left shared with
   the caller's array hides an in-place change from `Save`.
2. **Read it** in `readMetadata` (`read.go`). A single-valued Dublin Core
   element needs only `firstText(p.dcs(...))`. A value the file can hold in
   several encodings, as the sort name or series can, gets an `inStep`
   constructor in `instep.go` listing them, and reads through it.
3. **Write it:** add a row to `fields` (`write.go`). `single` covers a
   single-valued Dublin Core element. Otherwise give `differs`, `values` and
   `write`, writing through the `inStep` from step 2 where there is one. A
   field missing from `fields` is never saved, and `values` is what `Save`
   checks for characters XML cannot hold.

`TestEveryFieldRoundTrips` fills every `Metadata` field by reflection, so it
fails when any of these steps is missed.

### The pdf format: `pkg/pdf`

A field reaches `pkg/pdf` only if the format has a home for it: a standard
property, or calibre's namespace where calibre is the de facto standard.

- **Expose it on `pdf.Metadata`** (`pdf.go`).
- **Add a row to `fields`** (`pdf.go`), naming its XMP property and form,
  and its information dictionary or catalog key if it has one: `textField`
  for a string, `listField` for a slice. Reading, precedence, normalizing,
  validation and writing all walk that table. A field of another shape,
  as `Series` is, stays out of it and needs its own code at each of those
  steps.
- **Clone it** in `Metadata.clone` if it holds a slice or pointer.

`TestEveryFieldRoundTrips` and `TestSaveRefusesAnUnrepresentableCharacter`
in `pkg/pdf` fill every `Metadata` field by reflection, so they fail when
the row is missing.

### The library: `pkg/library`

5. **`book.Bib`** (`pkg/library/internal/book/book.go`) holds the parsed value.
6. **`book.Edits`** (`pkg/library/internal/book/edits.go`): add the pointer field.
   `HasBibEdits` counts a new field as an edit of the file by itself. A field
   stored in `meta.toml` instead must be cleared there, or every edit of it opens
   the file, and a signed one refuses it. A field some format cannot write gets a
   `Field` constant and a row in `Edits.OptionalFields`, and each format that
   does write it lists it in its own `OptionalFields`. Without the row, a format
   that lacks the field accepts the edit and loses it. Set the field in
   `Edits.Apply`, or every format accepts the edit and loses it.
7. **`Validate`**: reject what the index or a path cannot hold. A multi-valued
   field rejects repeats, since the index keys each entry on (book, value).
   Keep frontend rules out of it: a value a view cannot list is the view's to
   skip, not the library's to refuse. A value only some formats cannot hold is
   refused in those formats' `Check`.
8. **The translation layers** (`pkg/library/internal/cbz`,
   `pkg/library/internal/epub` and `pkg/library/internal/pdf`): in each format that holds the field, read it in
   `read` (`parse.go`), and set it in `write` (`write.go`). Add a multi-valued
   field to `dropRepeats` (`pkg/library/internal/formats/formats.go`), so a
   file that repeats a value cannot break the index.
9. **`ImmutableBook`** (`immutable.go`): add a getter, cloning a slice.

### The index: `pkg/library/internal/index`

10. **Schema** (`schema.sql`). Where a field goes depends on its shape:
    - A list of plain strings (tags, subjects), or a field some format lacks
      (rights), needs no schema. Add a row to `bookFields` (`fields.go`), and
      it is stored in `book_fields` in its source order. A filter on it
      selects from `book_fields` by that name.
    - A single-valued field every format has is a column on `books`.
    - A multi-valued field whose values have several parts, as contributors'
      name and role do, gets a `book_<name>` table with `ON DELETE CASCADE`
      and a `position` column.

    Step 11 applies to all three, since only a rebuild fills the field in for
    books already indexed. Steps 12 to 14 are for the last two.
11. **Bump `schemaVersion`** (`index.go`). The next start drops the index and
    rebuilds it from disk (adrs/0002-filesystem-as-source-of-truth.md), so no migration is written.
12. **Queries** (`queries.sql`), then regenerate with
    `cd pkg/library/internal/index && sqlc generate`.
13. **Writes**: `bookParams` for a column, or a `replace<Name>` built on
    `replaceRows` in `putRelations` for a table. Add a new table to the `DELETE` list in
    `rebuildTx`.
14. **Reads**: the column goes in `bookQuery.sql` and `scan.go`. A table is
    loaded in `hydrateBooks`, ordered by `position` when it has one.

### The frontends

15. **9P**: add the field file to `fields` (`internal/fs/book/fields.go`), and
    to the tree in `docs/namespace.md`. A grouping view, like `by-subjects/`,
    is a `keyedDir` registered in `fs.New`. Its keys go through
    `nameableKeys`, which drops a value that cannot name a directory. Add the
    view to `groupingViews` (`grouping_scenario_test.go`), which runs the rules
    every view shares.
16. **OPDS**: map it onto the publication in `toPublication`, if OPDS has a
    slot for it.

If the field should be searchable, continue with the next section.

## A query filter

A filter is answered twice. `index.Search` answers it in SQL, for ctl and
OPDS. `Query.Matches` answers it in Go, for the `search/` view over the
registry's books. The two must agree, or a bulk edit and the listing a user
checked it against select different books.

1. **Filter type** (`filter.go`): define a `<Name>Filter` with both `where`
   (the SQL clause, usually one `addIn`) and `matches` (the Go predicate). A
   type missing either does not satisfy `filter`.
2. **`index.Query`** (`query.go`): add the field with that type, and return it
   from `filters`. `TestEveryQueryFieldIsAFilter` fails until both are done.
3. **Alias**: add `<Name>Filter` to `pkg/library/types.go`.
4. **Syntax**: add the prefix to `textfmt.ParseQuery`. It serves both
   `search/` and ctl's id-specs.
5. **Parity test**: add cases to `TestSearchMatcherAgreesWithSQL`, and set the
   field in its every-field query. That test fails until the field is set
   there, and the case then runs the field through both matchers.

ctl's check for a bare id list (`idsOnly`) counts every `Query` field by
itself, so it needs no change.
