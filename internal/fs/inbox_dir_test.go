package fs

import "testing"

func TestInboxDirReplacesExistingChild(t *testing.T) {
	f := newFS()
	dir := newInboxDir(f, &fakeIngester{})

	if _, err := dir.Create(f, "same.epub", 0o644, 0); err != nil {
		t.Fatal(err)
	}

	if _, err := dir.Create(f, "same.epub", 0o644, 0); err != nil {
		t.Fatalf("recreate: %v", err)
	}

	if children := dir.Children(); len(children) != 1 {
		t.Errorf("children %v", children)
	}
}
