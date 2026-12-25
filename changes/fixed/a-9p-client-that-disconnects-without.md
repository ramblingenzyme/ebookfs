---
bump: patch
---
A 9P client that disconnects without closing its files no longer leaves them open on the server. An upload cut short this way is discarded, where before its partial file stayed in the inbox temp directory until the next restart.
