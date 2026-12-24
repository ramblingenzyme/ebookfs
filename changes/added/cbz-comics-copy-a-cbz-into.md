---
bump: minor
---
**CBZ comics.** Copy a CBZ into `inbox/` and it is stored, edited, searched, served over OPDS with its first page as the cover, and synced with KOReader. Edits are written to its `ComicInfo.xml`, which is added if it has none. The writers are the authors and the genres are the subjects. A comic is filed by series, volume and issue number, as in `Saga v02 #003.cbz`, and one that matches a held comic on all three is refused as a duplicate, whatever its title. With no title it is titled `Saga #3`, or after the file you copied in if it has no series and number. Its `volume` file sets the volume, and `echo > volume` clears it. The cover cannot be replaced. `library.FormatCBZ` names the format, and `Book.Fields()` holds the volume under `library.FieldVolume`.
