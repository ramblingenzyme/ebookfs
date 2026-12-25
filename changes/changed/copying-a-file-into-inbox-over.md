---
bump: patch
---
Copying a file into `inbox/` over 9P can take about half as long. The server accepts messages of 128 KiB plus their header, so a client that asks for that size sends each 128 KiB block that `cp` writes in one request. Before, the limit was 128 KiB with the header included, and every block took two.
