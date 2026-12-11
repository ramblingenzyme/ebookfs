-- Editing notes: sqlc's SQLite parser rejects an em dash anywhere in a comment,
-- and reads a comment line whose first word after the dashes is "name" as a
-- query-name directive. A bare comparison against COUNT(...) types the argument
-- as a string, so wrap it in CAST(... AS INTEGER) to get an int64.

-- Mutation operations

-- name: InsertBook :exec
INSERT INTO books (
    id, title, sort_title, pubdate, description, language, publisher,
    file_path, format, status, rating,
    date_added, date_modified, series_id, series_index,
    file_size, file_mtime, meta_mtime, meta_size
) VALUES (
    sqlc.arg(id), sqlc.arg(title), sqlc.narg(sort_title), sqlc.narg(pubdate),
    sqlc.arg(description), sqlc.arg(language), sqlc.arg(publisher),
    sqlc.arg(file_path), sqlc.arg(format), sqlc.arg(status), sqlc.arg(rating),
    sqlc.arg(date_added), sqlc.arg(date_modified),
    (SELECT id FROM series WHERE name = sqlc.narg(series_name)), sqlc.narg(series_index),
    sqlc.arg(file_size), sqlc.arg(file_mtime), sqlc.arg(meta_mtime), sqlc.arg(meta_size)
);

-- name: UpsertBook :exec
INSERT INTO books (
    id, title, sort_title, pubdate, description, language, publisher,
    file_path, format, status, rating,
    date_added, date_modified, series_id, series_index,
    file_size, file_mtime, meta_mtime, meta_size
) VALUES (
    sqlc.arg(id), sqlc.arg(title), sqlc.narg(sort_title), sqlc.narg(pubdate),
    sqlc.arg(description), sqlc.arg(language), sqlc.arg(publisher),
    sqlc.arg(file_path), sqlc.arg(format), sqlc.arg(status), sqlc.arg(rating),
    sqlc.arg(date_added), sqlc.arg(date_modified),
    (SELECT id FROM series WHERE name = sqlc.narg(series_name)), sqlc.narg(series_index),
    sqlc.arg(file_size), sqlc.arg(file_mtime), sqlc.arg(meta_mtime), sqlc.arg(meta_size)
)
ON CONFLICT(id) DO UPDATE SET
    title=excluded.title, sort_title=excluded.sort_title, pubdate=excluded.pubdate,
    description=excluded.description, language=excluded.language,
    publisher=excluded.publisher,
    file_path=excluded.file_path, format=excluded.format,
    status=excluded.status, rating=excluded.rating,
    date_added=excluded.date_added, date_modified=excluded.date_modified,
    series_id=excluded.series_id, series_index=excluded.series_index,
    file_size=excluded.file_size, file_mtime=excluded.file_mtime,
    meta_mtime=excluded.meta_mtime, meta_size=excluded.meta_size;

-- name: DeleteBook :exec
DELETE FROM books WHERE id = ?;

-- Author operations

-- name: DeleteBookAuthors :exec
DELETE FROM book_authors WHERE book_id = ?;

-- name: InsertBookAuthor :exec
INSERT INTO book_authors (book_id, position, name, sort_name) VALUES (?, ?, ?, ?);

-- Series operations

-- InsertSeries runs before the book's own insert, which looks the series id
-- up by its name. A missing row reads as NULL, and the series pairing CHECK
-- refuses that with series_index set, so a missed InsertSeries fails loudly.
-- name: InsertSeries :exec
INSERT OR IGNORE INTO series (name) VALUES (?);

-- Identifier operations

-- name: DeleteBookIdentifiers :exec
DELETE FROM identifiers WHERE book_id = ?;

-- name: InsertIdentifier :exec
INSERT INTO identifiers (book_id, scheme, value) VALUES (?, ?, ?);

-- Contributor operations

-- name: DeleteBookContributors :exec
DELETE FROM book_contributors WHERE book_id = ?;

-- name: InsertBookContributor :exec
INSERT INTO book_contributors (book_id, position, name, role) VALUES (?, ?, ?, ?);

-- Format field operations

-- name: DeleteBookFields :exec
DELETE FROM book_fields WHERE book_id = ?;

-- name: InsertBookField :exec
INSERT INTO book_fields (book_id, name, position, value) VALUES (?, ?, ?, ?);

-- Relationship loading

-- name: GetAuthorsByBookIDs :many
SELECT book_id, name, sort_name
FROM book_authors
WHERE book_id IN (sqlc.slice('book_ids'))
ORDER BY book_id, position;

-- name: GetIdentifiersByBookIDs :many
SELECT book_id, scheme, value
FROM identifiers
WHERE book_id IN (sqlc.slice('book_ids'))
ORDER BY book_id;

-- name: GetContributorsByBookIDs :many
SELECT book_id, name, role
FROM book_contributors
WHERE book_id IN (sqlc.slice('book_ids'))
ORDER BY book_id, position;

-- name: GetFieldsByBookIDs :many
SELECT book_id, name, value
FROM book_fields
WHERE book_id IN (sqlc.slice('book_ids'))
ORDER BY book_id, name, position;

-- Duplicate detection

-- BookExists is the ingest duplicate rule: this exact title, and this exact set
-- of author names. The book must have author_count authors and none outside the
-- slice, which together force the two sets to be equal. Order and repetition
-- never enter, so the same book credited "A & B" by one source and "B & A" by
-- another is one book. An empty slice expands to IN (NULL), never true, leaving
-- "has no authors". COUNT(*) on book_authors is the book's distinct author
-- count, since book_authors is UNIQUE on (book_id, name).

-- name: BookExists :one
SELECT EXISTS (
    SELECT 1 FROM books b
    WHERE b.title = sqlc.arg(title)
      AND (SELECT COUNT(*) FROM book_authors WHERE book_id = b.id)
          = CAST(sqlc.arg(author_count) AS INTEGER)
      AND NOT EXISTS (
          SELECT 1 FROM book_authors ba
          WHERE ba.book_id = b.id AND ba.name NOT IN (sqlc.slice('names')))
);

-- Stats operations

-- name: GetStats :one
SELECT
    COUNT(*) AS books,
    CAST(COALESCE(SUM(file_size), 0) AS INTEGER) AS total_size,
    MAX(date_added) AS last_added,
    MAX(date_modified) AS last_modified,
    (SELECT COUNT(DISTINCT name) FROM book_authors) AS authors,
    (SELECT COUNT(*) FROM series) AS series,
    (SELECT COUNT(DISTINCT f.value) FROM book_fields f WHERE f.name = sqlc.arg(tags_field)) AS tags
FROM books;

-- Drift detection

-- name: GetAllPathInfo :many
SELECT file_path, file_size, file_mtime, meta_mtime, meta_size FROM books
UNION ALL
SELECT file_path, file_size, file_mtime, meta_mtime, meta_size FROM skipped_books;

-- Cleanup

-- name: DeleteOrphanedSeries :exec
DELETE FROM series WHERE id NOT IN (SELECT series_id FROM books WHERE series_id IS NOT NULL);

-- Pending operations

-- name: InsertPendingOp :exec
INSERT INTO pending_ops (op_id) VALUES (?);

-- name: DeletePendingOp :exec
DELETE FROM pending_ops WHERE op_id = ?;

-- name: DeleteAllPendingOps :exec
DELETE FROM pending_ops;

-- name: CountPendingOps :one
SELECT COUNT(*) FROM pending_ops;

-- ID sequence operations

-- name: NextBookID :one
INSERT INTO book_id_seq DEFAULT VALUES RETURNING id;

-- name: LastIssuedBookID :one
SELECT CAST(COALESCE(MAX(id), 0) AS INTEGER) FROM book_id_seq;

-- name: InsertSkippedBook :exec
INSERT INTO skipped_books (file_path, file_size, file_mtime, meta_mtime, meta_size)
VALUES (?, ?, ?, ?, ?);

-- name: SetBookIDSequence :exec
INSERT INTO book_id_seq(id) VALUES(?) ON CONFLICT(id) DO NOTHING;

-- Facet listings

-- Ordered by sort_name, so "van Gogh" files under V. Collation is the
-- database's job, and no caller re-sorts. Books may disagree on an author's
-- sort name, so the least non-empty one decides, whatever order books were
-- written in; an author no book gives one sorts by name.
-- name: ListAuthors :many
SELECT name, COUNT(*) AS book_count
FROM book_authors
GROUP BY name
ORDER BY COALESCE(MIN(NULLIF(sort_name, '')), name), name;

-- name: ListSeries :many
SELECT s.name, COUNT(b.id) AS book_count
FROM series s
         JOIN books b ON b.series_id = s.id
GROUP BY s.id
ORDER BY s.name;

-- name: ListTags :many
SELECT f.value AS name, COUNT(DISTINCT f.book_id) AS book_count
FROM book_fields f
WHERE f.name = sqlc.arg(tags_field)
GROUP BY f.value
ORDER BY f.value;
