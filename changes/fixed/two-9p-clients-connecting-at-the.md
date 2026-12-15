---
bump: patch
---
Two 9P clients connecting at the same moment could be given the same connection id, so a write one of them buffered could be committed as the other's. Connections are now set up one at a time.
