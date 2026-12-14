package views

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/fstest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func TestIDEntryName(t *testing.T) {
	tests := []struct {
		name string
		book *library.Book
		pad  int
		want string
	}{
		{
			name: "no padding for small id",
			book: makeBook(t, 1, "Test", "Author"),
			want: "1. Test",
		},
		{
			name: "no padding when pad is 0",
			book: makeBook(t, 42, "Test", "Author"),
			pad:  0,
			want: "42. Test",
		},
		{
			name: "two-digit padding",
			book: makeBook(t, 5, "Padded", "Author"),
			pad:  2,
			want: "05. Padded",
		},
		{
			name: "two-digit padding at boundary",
			book: makeBook(t, 10, "Boundary", "Author"),
			pad:  2,
			want: "10. Boundary",
		},
		{
			name: "three-digit padding",
			book: makeBook(t, 42, "Large", "Author"),
			pad:  3,
			want: "042. Large",
		},
		{
			name: "four-digit padding",
			book: makeBook(t, 1, "Huge", "Author"),
			pad:  4,
			want: "0001. Huge",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := idEntryName(tc.book, padAt(tc.pad))
			if got != tc.want {
				t.Errorf("idEntryName = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestByIDDirRepadsPast99(t *testing.T) {
	reg := newTestRegistry(t)
	d := NewByIDDir(reg)

	b1 := makeBook(t, 1, "First", "Author")
	b2 := makeBook(t, 100, "Hundredth", "Author")

	reg.Load(b1)
	reg.Load(b2)

	fstest.ChildCount(t, d, 2)
	fstest.HasChild(t, d, "001. First")
	fstest.HasChild(t, d, "100. Hundredth")
}

// Removing an unknown id is a no-op. A book is registered so the no-op is
// observable rather than inferred from the absence of a panic.
func TestByIDDirRemoveUnknown(t *testing.T) {
	reg := newTestRegistry(t)
	d := NewByIDDir(reg)
	reg.Load(makeBook(t, 1, "Kept", "Author"))

	removeBookFromView(t, reg, d, 999)

	fstest.HasChild(t, d, "1. Kept")
}
