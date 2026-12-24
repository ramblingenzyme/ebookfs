# pkg/cbz

Reads the pages, cover and metadata of CBZ files, and edits the metadata. A CBZ
is a zip archive of comic page images, described by a `ComicInfo.xml` entry.

## What it does

- Lists the pages in reading order, and reads any entry
- Exposes the first page as the cover
- Reads and writes `ComicInfo.xml`, and creates it if the archive has none

## What it doesn't do

- CBR, CB7 and CBT: only zip archives open
- Page editing: no adding, removing, reordering or replacing images
- The other `ComicInfo.xml` elements, such as `Penciller`, `Tags`, `Web` and
  `Pages`. They are not reported, but survive a save.
- Metadata in the zip comment, as ComicBookLover writes it. The comment
  survives a save.
- Building archives from scratch

## Metadata coverage

All fields are read and written.

| Field | Element | Form |
|-------|---------|------|
| Title | `Title` | |
| Series | `Series` | |
| Number | `Number` | any text, such as `1A`, `0.5` or `-1` |
| Volume | `Volume` | a number or a year |
| Writers | `Writer` | comma separated |
| Summary | `Summary` | keeps its line breaks |
| Publisher | `Publisher` | |
| Genres | `Genre` | comma separated |
| Language | `LanguageISO` | |
| Date | `Year`, `Month`, `Day` | each part may be missing |

`-1` in `Volume` or a date part means none, as the schema's defaults do. A date
part that is not a number reads as 0.

## What no spec settles

The schema (v2.0, and the v2.1 draft) describes `ComicInfo.xml` but not the
archive around it. These rules are this package's:

- **Page order** is by entry name, ignoring case, with `page10` after `page9`.
  The `Pages` element is not consulted, so a page it types `FrontCover` is not
  the cover unless it comes first.
- **Pages** are the entries with an image extension: jpg, jpeg, png, gif, webp,
  avif, jxl, bmp, tif or tiff. Dotfiles and `__MACOSX/` are skipped. A zip with
  no page is `ErrNotCBZ`.
- **`ComicInfo.xml`** is matched in any case, in any folder, and the one nearest
  the root wins.
- **Element names** match in any case, since some taggers write `<writer>`.

## Writing

`Save` does nothing if no field changed since `Open`. Otherwise it writes only
the elements whose fields changed:

- An empty field removes its element.
- A new element goes where the schema's sequence puts it.
- An element that appears more than once is reduced to the edited one.
- A repeated writer or genre is written once.
- Markup inside an edited element, such as a comment or CDATA section, is
  replaced by plain text.

Every other entry is copied without recompressing it. Entry order and the zip
comment are kept. A new `ComicInfo.xml` goes at the archive's root, after the
other entries.

It refuses these values, with `ErrInvalidValue`:

- a writer or genre holding a comma, which would read back as two
- a volume that is not a whole number
- a date that does not exist, a month without a year, or a day without a month
- a character XML 1.0 cannot represent

`Save` builds the new file beside the original, reopens it to check that it
reads back the `Book`'s metadata, and renames it into place with the original's
permissions. A failed save leaves the original unchanged. A crash mid-save can
leave the temporary file behind. Its name matches `SaveTempPattern`, for a
caller that sweeps them.

## Size limits

An entry over 32 MiB, or a `ComicInfo.xml` over 16 MiB, is refused with
`ErrTooLarge`. The limits do not apply to the entries `Save` copies.
