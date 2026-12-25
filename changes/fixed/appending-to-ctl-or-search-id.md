---
bump: patch
---
Appending to `ctl` or `search/<id>/ctl` on a mount, as `echo "add-tag sf 1" >> ctl` does, runs the command. Before, it failed as an unknown command if another command had been written about a second earlier or less.
