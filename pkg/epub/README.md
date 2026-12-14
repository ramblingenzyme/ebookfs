# pkg/epub

Reads and writes metadata in EPUB package documents. Handles both EPUB 2 and EPUB 3 formats.

## What it does

- Opens EPUB files and parses the package document (OPF)
- Reads metadata: title, authors, series, description, language, publisher, rights, subjects, contributors, publication date, identifiers, cover image
- Writes metadata changes back to the EPUB file
- Preserves unknown metadata, namespace declarations, and CDATA sections
- Handles EPUB 2/3 differences transparently (e.g., series encoding, role attributes)

## What it doesn't do

- Structural editing (no adding/removing spine items, manifest items, or content documents)
- Content parsing (no text extraction, no navigation document parsing)
- Format conversion (no EPUB 2 → EPUB 3, no kepub conversion)
- Validation beyond basic archive structure
- Creating EPUBs from scratch

## Metadata coverage

| Field | Read | Write | EPUB 2 | EPUB 3 |
|-------|------|-------|--------|--------|
| Title | ✓ | ✓ | ✓ | ✓ |
| Sort title | ✓ | ✓ | ✓ (calibre:*) | ✓ (file-as) |
| Authors | ✓ | ✓ | ✓ (opf:role) | ✓ (role refinement) |
| Series | ✓ | ✓ | ✓ (calibre:*) | ✓ (belongs-to-collection) |
| Description | ✓ | ✓ | ✓ | ✓ |
| Language | ✓ | ✓ | ✓ | ✓ |
| Publisher | ✓ | ✓ | ✓ | ✓ |
| Rights | ✓ | ✓ | ✓ | ✓ |
| Subjects | ✓ | ✓ | ✓ | ✓ (authority/term) |
| Contributors | ✓ | ✓ | ✓ (opf:role) | ✓ (role refinement) |
| Publication date | ✓ | ✗ | ✓ | ✓ |
| Identifiers | ✓ | ✗ | ✓ | ✓ |
| Cover image | ✓ | ✓ | ✓ | ✓ |

## Spec handling

Real files use parts of the specs that simpler readers miss. This package reads
and writes them as follows.

- **Refinements.** A `refines` value may be a path-qualified URL such as
  `content.opf#creator01` (EPUB 3.3 §5.3.6), so only its fragment is matched.
  A refinement this package writes uses a fragment alone.
- **Vocabulary prefixes.** A document may bind its own prefix to a known
  vocabulary in the `prefix` attribute (EPUB 3.3 D.1.4), whose pairs may wrap
  across lines. Properties and schemes are compared by the URL they expand to,
  so a rebound prefix still names ONIX. A write spells each name with a prefix
  the document binds to the right vocabulary, declaring one if needed.
- **Series.** A `belongs-to-collection` is the series only when its
  `collection-type` is `series` with no `scheme`. D.3.4 defines that value
  only for an unschemed type, so `series` from another code list is not ours,
  and neither is a `set` or an untyped collection. A file with no such
  collection falls back to calibre's `calibre:series` metas. Renaming the
  series rewrites it in place and leaves any parent collection (D.3.3) alone.
- **OPF 2.0 wrappers.** Metadata may sit inside `dc-metadata` and `x-metadata`
  (OPF 2.0 §2.2). Reads look inside them. Writes put Dublin Core elements in
  `dc-metadata` and metas in `x-metadata`, creating `x-metadata` when the file
  has only `dc-metadata`.
- **EPUB 2 attributes.** `opf:role` and `opf:file-as` are always written with
  a prefix bound to the OPF namespace, declaring one if the document has none.
  A default namespace does not apply to attributes (XML Namespaces §6.2).
- **Cover image.** The first manifest item whose `properties` holds the
  `cover-image` token (EPUB 3.3 §5.9.1), then the item `<meta name="cover">`
  names. Either is skipped if its media type is empty or contains `xml` or
  `html`, as calibre does, since markup is a cover page and not an image.
  Failing both, the last image item whose id contains `cover` is taken.
- **Empty elements.** An empty `dc:title`, `dc:creator` or `dc:date` is
  skipped, so the next one counts and the book still opens.
- **OCF attributes.** Attribute values in `container.xml` and
  `encryption.xml` have their whitespace collapsed (XML 1.0 §3.3.3), which
  `encoding/xml` does not do. A path there is percent-decoded, and the name as
  written is tried too, since some producers write `%20` into the entry name
  itself.
- **Encryption.** An entry `encryption.xml` lists under font obfuscation still
  counts as editable. Any other algorithm blocks an edit that would rewrite it.

Where a field has more than one encoding, such as calibre's metas beside the
EPUB 3 refinements, an edit rewrites every encoding the file holds
([ADR-0036](../../adrs/0036-epub-writes-keep-every-encoding-of-a-field-in-step.md)).
A value repeated in a list field is written once, at its first position
([ADR-0037](../../adrs/0037-a-repeated-value-in-a-list-field-counts-once-at-its-first-position.md)).

## Preservation guarantees

When writing metadata changes, the package preserves:
- Unknown metadata elements and attributes
- Namespace declarations
- CDATA sections
- Entry order in the ZIP archive, except that `mimetype` is moved first
- Modification times and compression methods, except that `mimetype` is
  rewritten stored, with no extra field and exactly `application/epub+zip`, as
  OCF requires
- Refinements on elements that aren't being edited

The package refuses to edit:
- Signed EPUBs (would invalidate the signature)
- Encrypted entries (would corrupt them)
- A cover entry in a format other than JPEG or PNG, which `SetCover` cannot
  replace in place
- A changed field holding a character XML 1.0 cannot represent, such as a
  control character other than tab, newline or carriage return (would leave a
  package document strict readers reject)
- Cover data that is not a JPEG or PNG, or not in the cover entry's format

The first three wrap `ErrUneditable`, since no value avoids them. The last two
wrap `ErrInvalidValue`, since a different value can succeed.

`Save` builds the new file beside the original and renames it into place, so a
failed save leaves the original unchanged. A crash mid-save can leave the
temporary file behind. Its name matches `SaveTempPattern`, for a caller that
sweeps them.

## Size limits

An entry's declared size is whatever the file claims, so a small file can
inflate to gigabytes. Two limits bound what the package holds in memory:

- No entry over 32 MiB is decompressed. `ReadEntry` and `Cover` return an
  error for one, and the rest of the book stays usable. `Open` fails when the
  entry is one it reads itself: `mimetype`, `META-INF/container.xml` or the
  package document. `Save` fails on an oversized `META-INF/encryption.xml`.
- `Open` refuses a package document over 16 MiB, since parsing it costs several
  times its size.

Either refusal wraps `ErrTooLarge`.

## Simplifications

### Repeatable-but-single-valued fields

The EPUB spec allows some Dublin Core elements to repeat (description, language, publisher, rights), but this package treats them as single-valued:

- **Read**: returns the first non-empty element
- **Write**: modifies the primary element; extras survive untouched

This matches the practical reality that most books have one description, one language, one publisher, and one rights statement. The spec allows repetition for edge cases (co-publishers, multi-language descriptions), but those are rare in personal libraries.

### Subject reconciliation

Subjects are repeatable and can carry refinements (authority/term) in EPUB 3. When writing subjects, the package reconciles by text: matching subjects are reused (preserving their refinements), unmatched subjects are removed, and new subjects get new elements.

### Contributor reconciliation

Contributors are reconciled by name. Matching contributors are reused (preserving their role and file-as refinements), unmatched contributors are removed, and new contributors get new elements.
