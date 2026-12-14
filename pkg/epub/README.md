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

- **Refinements.** Only the fragment of a `refines` URL is matched, since
  EPUB 3.3 §5.3.6 allows a path such as `content.opf#creator01`.
- **Vocabulary prefixes.** Properties and schemes are compared by the URL they
  expand to, so a prefix the document rebinds (D.1.4) still matches. Writes use
  whichever prefix the document binds to the right vocabulary.
- **Series.** The series is the `belongs-to-collection` whose `collection-type`
  is `series` with no `scheme` (D.3.4), else calibre's `calibre:series` metas.
- **OPF 2.0 wrappers.** Metadata inside `dc-metadata` and `x-metadata`
  (OPF 2.0 §2.2) is read, and edits stay inside them.
- **EPUB 2 attributes.** `opf:role` and `opf:file-as` always get a declared
  prefix, since a default namespace does not apply to attributes
  (XML Namespaces §6.2).
- **Cover image.** The first item with the `cover-image` property (§5.9.1),
  else the item `<meta name="cover">` names, else the last image whose id
  contains `cover`. An item whose media type is markup is skipped.
- **Empty elements.** An empty `dc:title`, `dc:creator` or `dc:date` is
  skipped.
- **OCF attributes.** Values in `container.xml` and `encryption.xml` have
  their whitespace collapsed (XML 1.0 §3.3.3). Paths are percent-decoded, with
  the name as written as a fallback.
- **Encryption.** Font obfuscation does not block an edit. Other encryption
  blocks any edit that rewrites the entry.

An edit keeps calibre's metas in step with the EPUB 3 encoding
([ADR-0036](../../adrs/0036-epub-writes-keep-every-encoding-of-a-field-in-step.md)),
and writes a repeated list value once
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

The package refuses to edit these files, with `ErrUneditable`:
- Signed EPUBs (would invalidate the signature)
- Encrypted entries (would corrupt them)
- A cover entry other than JPEG or PNG, which `SetCover` cannot replace in place

It refuses these values, with `ErrInvalidValue`:
- A changed field holding a character XML 1.0 cannot represent, such as a
  control character other than tab, newline or carriage return (would leave a
  package document strict readers reject)
- Cover data that is not a JPEG or PNG in the cover entry's format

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

Both refusals wrap `ErrTooLarge`.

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
