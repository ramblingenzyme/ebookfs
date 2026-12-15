---
bump: patch
---
Editing a book over 9P no longer makes it briefly vanish for other clients. Reading or opening a book's files while another client edited it could fail with "file not found". Now only an edit that renames the book or changes its grouping (author, tags, subjects, status or series) moves it, and only in the listings it changes.
