CREATE TABLE books
(
    id            INTEGER PRIMARY KEY,
    title         TEXT    NOT NULL,
    -- '' is stored as NULL, so each has exactly one spelling of "none".
    sort_title    TEXT CHECK (sort_title <> ''),
    pubdate       TEXT CHECK (pubdate <> ''),
    description   TEXT    NOT NULL DEFAULT '',
    language      TEXT    NOT NULL DEFAULT '',
    publisher     TEXT    NOT NULL DEFAULT '',
    file_path     TEXT    NOT NULL UNIQUE,
    format        TEXT    NOT NULL,
    -- What makes two books duplicates, in the form the book's format gives it.
    -- Not UNIQUE: only ingest refuses a duplicate, so an edit can make one.
    identity      TEXT    NOT NULL,
    status        TEXT    NOT NULL DEFAULT 'unread',
    rating        REAL    NOT NULL DEFAULT 0, -- validated as 0–5 float (e.g. 4.75) in edits.Validate; rounded to 2dp on write
    date_added    TEXT    NOT NULL,
    date_modified TEXT    NOT NULL,
    series_id     INTEGER REFERENCES series (id),
    -- The book's position in its series, stored as written: EPUB 3.3 D.3.7
    -- allows decimal-separated levels ("2.2.1"), which no numeric type holds.
    -- Nothing orders by this column; the by-series view sorts on the padded
    -- entry name it builds itself.
    series_index  TEXT,
    -- Drift bookkeeping: both files' sizes and mtimes as observed by one stat
    -- per file. The file's name is compared too, via file_path above —
    -- rename preserves size and mtime, so those alone cannot see it.
    -- mtimes in Unix nanoseconds because that round-trips a
    -- time.Time losslessly (RFC3339, used for the date columns above, truncates
    -- to whole seconds). Comparison happens in Go, not SQL.
    -- 0 means "never recorded" and reads back as drift.
    -- file_size is also the book's length as reported over 9P and the size
    -- export sizing needs: every write path stats the file and fails if it
    -- cannot, so the one observation serves both and there is no "unknown"
    -- case for readers to guard against.
    file_size     INTEGER NOT NULL DEFAULT 0,
    file_mtime    INTEGER NOT NULL DEFAULT 0,
    meta_mtime    INTEGER NOT NULL DEFAULT 0,
    meta_size     INTEGER NOT NULL DEFAULT 0,
    CHECK ((series_id IS NULL) = (series_index IS NULL))
);

-- Authors and contributors are per book, as each file states them, with no
-- table of people behind them: two books may give one author different sort
-- names, and the index holds what each says rather than picking a winner.
CREATE TABLE book_authors
(
    book_id   INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    position  INTEGER NOT NULL,
    name      TEXT    NOT NULL,
    sort_name TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (book_id, position),
    UNIQUE (book_id, name)
) WITHOUT ROWID;

CREATE TABLE series
(
    id   INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE identifiers
(
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    book_id INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    scheme  TEXT    NOT NULL,
    value   TEXT    NOT NULL,
    UNIQUE (book_id, scheme)
);

CREATE TABLE book_contributors
(
    book_id  INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    name     TEXT    NOT NULL,
    role     TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (book_id, position),
    UNIQUE (book_id, name, role)
) WITHOUT ROWID;

-- Every field that is a list of plain strings or that not every format has,
-- by name: a Bib or Meta field (fields.go names those) or one only the book's
-- format gives meaning to. A multi-valued field is one row per value, in the
-- order its source holds them; a name with no rows is absent. WITHOUT ROWID
-- clusters a book's rows together on disk, so hydrating them is one range scan.
CREATE TABLE book_fields
(
    book_id  INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    name     TEXT    NOT NULL,
    position INTEGER NOT NULL,
    value    TEXT    NOT NULL,
    PRIMARY KEY (book_id, name, position)
) WITHOUT ROWID;

CREATE TABLE book_id_seq
(
    id INTEGER PRIMARY KEY AUTOINCREMENT
);

-- Book directories a rebuild walked but could not index (unreadable meta.toml,
-- unparseable file), with the file state they had at the time. Without this,
-- drift detection sees a directory on disk with no books row and reports drift,
-- so one corrupt file would reindex the whole library on every startup forever.
-- Recording the file state keeps it self-healing: repair the file and its mtime
-- changes, which reads as drift and earns the book another indexing attempt.
CREATE TABLE skipped_books
(
    file_path  TEXT PRIMARY KEY,
    file_size  INTEGER NOT NULL DEFAULT 0,
    file_mtime INTEGER NOT NULL DEFAULT 0,
    meta_mtime INTEGER NOT NULL DEFAULT 0,
    meta_size  INTEGER NOT NULL DEFAULT 0
);

-- Each mutation inserts its own row (autocommit, outside the SQL transaction)
-- before touching the store, and deletes it inside the commit transaction.
-- On startup, a non-empty table means an operation may not have completed.
CREATE TABLE pending_ops
(
    op_id TEXT PRIMARY KEY
);

CREATE INDEX idx_books_identity ON books (identity);
CREATE INDEX idx_books_status ON books (status);
CREATE INDEX idx_books_pubdate ON books (pubdate);
CREATE INDEX idx_books_date_added ON books (date_added);
CREATE INDEX idx_books_sort_title ON books (sort_title);
CREATE INDEX idx_books_series_id ON books (series_id);
-- Serves the author filter and facet, which look up and group by name.
CREATE INDEX idx_book_authors_name ON book_authors (name, sort_name);
-- Serves the tag and subject filters and facets, which look up by value.
CREATE INDEX idx_book_fields_value ON book_fields (name, value);
