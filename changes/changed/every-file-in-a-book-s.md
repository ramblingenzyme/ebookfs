---
bump: patch
---
Every file in a book's directory now reports a 9P version that rises each time the book is edited, so a client that caches files can tell when to fetch them again. Before, they all reported version 0.
