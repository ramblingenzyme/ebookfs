---
status: accepted
date: 2026-12-20
---

# Each format chooses the directory its books are grouped under; comics group by series

## Context and Problem Statement

Amends [ADR-0021](0021-directory-layout-by-author-display-name.md).

ADR-0021 groups every book under its authors' display names. A comic credits
several people, and the team changes partway through a run, so one series
scatters across a directory per team. Readers find a comic by series and issue
number.

Ingest refuses a book whose title and set of authors match one already held.
Two issues of a series can share both.

## Considered Options

- Group every format by author, as ADR-0021 does
- Group any book that has a series by series
- Let each format choose the grouping, with comics grouped by series
- Store comics under a separate root

## Decision Outcome

Each format chooses its grouping and what makes two books duplicates.

- **Epub and PDF** group by author. Two books with the same title and set of
  authors are duplicates, whatever their formats, since showing one book with
  several files would change every frontend.
- **CBZ** groups by series. The directory and file names hold the series, the
  volume if there is one, and the issue number, padded to sort in reading
  order. A long name is cut in the series, never in the volume or number.
  Comics are duplicates when all three match. Volume counts because a
  relaunched series starts again at issue 1.
- **A CBZ missing its series or issue number** follows the epub and PDF rules.

Grouping every format by series would move each epub that has one on the next
startup. A separate root needs a second scan for no gain. Each book still has
its own directory ending in ` (id)` (ADR-0006, ADR-0029).

### Consequences

Editing a comic's series, volume or issue number moves its directory. A second
scan of an issue is refused even when its title or credits differ. The 9P
`by-author/` view reads the index, so the disk layout does not change it.
