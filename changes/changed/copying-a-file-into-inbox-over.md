---
bump: patch
---
Copying a file into `inbox/` over 9P can take about half as long, since the server now takes a 128 KiB block and its header in one request rather than two.
