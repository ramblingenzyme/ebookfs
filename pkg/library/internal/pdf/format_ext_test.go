package pdf_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/pdf"
)

// A damaged PDF is still detected, so Parse can say what is wrong with it.
func TestDetect(t *testing.T) {
	for data, want := range map[string]bool{
		"%PDF-1.7\n and then nothing":       true,
		"mailer junk\n%PDF-1.7":             true,
		strings.Repeat(" ", 2048) + "%PDF-": false,
		"PK\x03\x04":                        false,
		"":                                  false,
	} {
		path := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}

		if got, err := pdf.NewFormat().Detect(path); err != nil || got != want {
			t.Errorf("Detect(%.20q) = %v, %v, want %v", data, got, err, want)
		}
	}
}

func TestReader(t *testing.T) {
	r, err := pdf.NewFormat().Open(build(t, nil, everyProperty), "")
	if err != nil {
		t.Fatal(err)
	}

	head := make([]byte, 5)
	if _, err := r.ReadAt(head, 0); err != nil || string(head) != "%PDF-" {
		t.Errorf("ReadAt = %q, %v", head, err)
	}

	if _, err := r.Cover(); !errors.Is(err, formats.ErrNoCover) {
		t.Errorf("Cover err = %v, want ErrNoCover", err)
	}

	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	_, readErr := r.ReadAt(head, 0)
	_, coverErr := r.Cover()

	for _, err := range []error{readErr, coverErr, r.Close()} {
		if !errors.Is(err, formats.ErrClosed) {
			t.Errorf("after Close, err = %v, want ErrClosed", err)
		}
	}
}
