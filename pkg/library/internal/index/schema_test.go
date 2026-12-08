package index

import "testing"

// The index's writers cannot produce these rows, so each is written as raw SQL:
// the point is that the schema itself refuses them.
func TestSchemaRejectsBrokenInvariants(t *testing.T) {
	const book = `INSERT INTO books (id, title, file_path, date_added, date_modified, sort_title, pubdate, series_id, series_index)
		VALUES (?, 'T', ?, '', '', ?, ?, ?, ?)`

	cases := []struct {
		name string
		sql  string
		args []any
	}{
		{"duplicate file path", book, []any{2, "a.epub", nil, nil, nil, nil}},
		{"empty sort title", book, []any{2, "b.epub", "", nil, nil, nil}},
		{"empty pubdate", book, []any{2, "b.epub", nil, "", nil, nil}},
		{"series without index", book, []any{2, "b.epub", nil, nil, 1, nil}},
		{"index without series", book, []any{2, "b.epub", nil, nil, nil, "1"}},
		{"repeated author position", `INSERT INTO book_authors (book_id, author_id, position) VALUES (1, 2, 0)`, nil},
		{"repeated contributor position", `INSERT INTO book_contributors (book_id, contributor_id, position) VALUES (1, 2, 0)`, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idx := openTestIndex(t)

			for _, stmt := range []string{
				`INSERT INTO series (id, name) VALUES (1, 'S')`,
				`INSERT INTO books (id, title, file_path, date_added, date_modified) VALUES (1, 'T', 'a.epub', '', '')`,
				`INSERT INTO authors (id, name, sort_name) VALUES (1, 'A', 'A'), (2, 'B', 'B')`,
				`INSERT INTO book_authors (book_id, author_id, position) VALUES (1, 1, 0)`,
				`INSERT INTO contributors (id, name) VALUES (1, 'C'), (2, 'D')`,
				`INSERT INTO book_contributors (book_id, contributor_id, position) VALUES (1, 1, 0)`,
			} {
				if _, err := idx.db.Exec(stmt); err != nil {
					t.Fatalf("seeding %q: %v", stmt, err)
				}
			}

			if _, err := idx.db.Exec(tc.sql, tc.args...); err == nil {
				t.Errorf("schema accepted %s", tc.name)
			}
		})
	}
}
