---
bump: patch
---
Kobalt can sync a book that no device has synced before. The kosync server answered with a blank reading position, which Kobalt refused as an invalid response. It now reports no progress, as it does for a book it does not know.
