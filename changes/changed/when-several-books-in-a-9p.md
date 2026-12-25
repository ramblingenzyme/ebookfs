---
bump: patch
---
When several books in a 9P listing share a title, the one added first keeps the plain name and the others get their id after it. Before, it depended on the order they were loaded and edited, and could change on a restart. In `recent/` the newest keeps it.
