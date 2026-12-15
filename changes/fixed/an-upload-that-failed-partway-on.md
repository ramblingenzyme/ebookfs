---
bump: patch
---
An upload that failed partway, on a full or failing disk, no longer leaves its book file in the library where no reindex lists it. Ingest still reports the failure, and nothing of the book is left to show up or go missing later.
