---
bump: patch
---
Interrupting a 9P request, as Ctrl-C on a mounted file does, no longer risks a later request on the same connection receiving the interrupted one's answer.
