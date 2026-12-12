package index

import "testing"

// The index's writers cannot produce these rows, so each is written as raw SQL:
// the point is that the schema itself refuses them.
func TestSchemaRejectsBrokenInvariants(t *testing.T) {
	const book = `INSERT INTO books (id, title, file_path, format, date_added, date_modified, sort_title, pubdate, series_id, series_index)
		VALUES (?, 'T', ?, 'epub', '', '', ?, ?, ?, ?)`

	cases := []struct {
		name string
		sql  string
		args []any
	}{
		{"duplicate file path", book, []any{2, "a.epub", nil, nil, nil, nil}},
		{"missing format", `INSERT INTO books (id, title, file_path, date_added, date_modified) VALUES (2, 'T', 'b.epub', '', '')`, nil},
		{"empty sort title", book, []any{2, "b.epub", "", nil, nil, nil}},
		{"empty pubdate", book, []any{2, "b.epub", nil, "", nil, nil}},
		{"series without index", book, []any{2, "b.epub", nil, nil, 1, nil}},
		{"index without series", book, []any{2, "b.epub", nil, nil, nil, "1"}},
		{"repeated author position", `INSERT INTO book_authors (book_id, position, name) VALUES (1, 0, 'B')`, nil},
		{"repeated author", `INSERT INTO book_authors (book_id, position, name) VALUES (1, 1, 'A')`, nil},
		{"repeated contributor position", `INSERT INTO book_contributors (book_id, position, name) VALUES (1, 0, 'D')`, nil},
		{"repeated contributor", `INSERT INTO book_contributors (book_id, position, name, role) VALUES (1, 1, 'C', 'edt')`, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idx := openTestIndex(t)

			for _, stmt := range []string{
				`INSERT INTO series (id, name) VALUES (1, 'S')`,
				`INSERT INTO books (id, title, file_path, format, date_added, date_modified) VALUES (1, 'T', 'a.epub', 'epub', '', '')`,
				`INSERT INTO book_authors (book_id, position, name) VALUES (1, 0, 'A')`,
				`INSERT INTO book_contributors (book_id, position, name, role) VALUES (1, 0, 'C', 'edt')`,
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
