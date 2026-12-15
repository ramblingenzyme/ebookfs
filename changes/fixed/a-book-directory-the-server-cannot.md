---
bump: patch
---
A book directory the server cannot read no longer stops the library from starting. It is logged and skipped, and the rest of the library opens. The book is missing from the library until its directory is readable again, and returns on the next startup after that.
