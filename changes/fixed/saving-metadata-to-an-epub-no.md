---
bump: patch
---
Saving metadata to an epub no longer makes the file readable only by its owner. `pkg/epub` gave the rewritten file mode 0600 whatever it had before, so a 0644 book in a shared library became unreadable to other users after one edit. The file keeps its mode, as a PDF already did.
