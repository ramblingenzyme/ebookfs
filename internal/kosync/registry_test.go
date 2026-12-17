package kosync

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func TestReadSidecarCorrupt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kosync.json"), []byte("not json {{{"), 0o644); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	_, err = readSidecar(root)
	if err == nil {
		t.Fatal("expected error on corrupt sidecar")
	}
}

type fakeLib struct {
	library.HookBase
	books    map[int64]*library.Book
	sidecars map[int64]map[string][]byte // bookID → filename → data
	searchFn func() ([]*library.Book, error)
	updateFn func(int64, func(*library.Book) *library.Edits) (*library.Book, bool, error)
}

func (f *fakeLib) AddHook(library.Hook) error { return nil }

func (f *fakeLib) Search(library.Query) ([]*library.Book, error) {
	if f.searchFn != nil {
		return f.searchFn()
	}

	var out []*library.Book
	for _, b := range f.books {
		out = append(out, b)
	}

	return out, nil
}

func (f *fakeLib) Get(id int64) (*library.Book, error) {
	if b, ok := f.books[id]; ok {
		return b, nil
	}

	return nil, library.ErrBookNotFound
}

func (f *fakeLib) Content(int64) (library.Reader, error) { return nil, errors.New("not implemented") }

func (f *fakeLib) Update(id int64, fn func(*library.Book) *library.Edits) (*library.Book, bool, error) {
	if f.updateFn != nil {
		return f.updateFn(id, fn)
	}

	b, err := f.Get(id)

	return b, false, err
}

func (f *fakeLib) WithSidecars(id int64, fn func(*os.Root) error) error {
	if _, ok := f.sidecars[id]; !ok {
		return library.ErrBookNotFound
	}

	dir, err := os.MkdirTemp("", "kosync")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	return fn(root)
}

func (f *fakeLib) ReadSidecar(id int64, name string) ([]byte, error) {
	if m, ok := f.sidecars[id]; ok {
		if data, ok := m[name]; ok {
			return data, nil
		}
	}

	return nil, os.ErrNotExist
}

func TestStoreProgress(t *testing.T) {
	dir := t.TempDir()

	reg := newDocRegistry()
	reg.data["doc1"] = 42

	sidecarFile := filepath.Join(dir, "kosync.json")
	sd := SidecarData{DocumentIDs: []string{"doc1"}}
	raw, _ := json.Marshal(sd)

	if err := os.WriteFile(sidecarFile, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	lib := &fakeLib{
		books:    map[int64]*library.Book{},
		sidecars: map[int64]map[string][]byte{42: {"kosync.json": raw}},
	}

	progress := Progress{Percentage: 0.75, Progress: "ch3", Device: "kindle"}

	bookID, ts, found, err := reg.StoreProgress(lib, "doc1", progress)
	if err != nil {
		t.Fatal(err)
	}

	if !found {
		t.Error("found should be true")
	}

	if bookID != 42 {
		t.Errorf("bookID = %d", bookID)
	}

	if ts == 0 {
		t.Error("timestamp not set")
	}
}

// A request that looks a document up just before its book's delete commits
// reaches the library after it. The stale entry answers as an unknown
// document, not a server error.
func TestStaleEntryIsAnUnknownDocument(t *testing.T) {
	reg := newDocRegistry()
	reg.data["doc1"] = 42

	lib := &fakeLib{books: map[int64]*library.Book{}}

	if _, _, found, err := reg.StoreProgress(lib, "doc1", Progress{Percentage: 0.5}); found || err != nil {
		t.Errorf("StoreProgress: found %v, %v", found, err)
	}

	if _, _, found, err := reg.ReadProgress(lib, "doc1"); found || err != nil {
		t.Errorf("ReadProgress: found %v, %v", found, err)
	}
}
