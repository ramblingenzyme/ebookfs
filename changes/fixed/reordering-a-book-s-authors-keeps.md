---
bump: patch
---
Reordering a book's authors keeps each author's sort name and role beside their name in the epub, and keeps the file's indentation and any comments between authors. Before, those lines stayed in the old order and the moved names lost their indentation. Readers still paired them correctly, since each refers to its author by id, but the package document no longer read straight.
