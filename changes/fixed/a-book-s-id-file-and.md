---
bump: patch
---
A book's `id` file and the root `help` file are read-only over 9P again. Writing to either used to change what it showed until the server restarted, and opening one with truncation emptied it.
