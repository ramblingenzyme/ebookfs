package ncx_test

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/ncx"
)

func TestParseNoNCX(t *testing.T) {
	_, err := ncx.Parse([]byte("<html></html>"))
	if err == nil {
		t.Fatal("expected error for missing ncx element")
	}
}

func TestApplyUnchanged(t *testing.T) {
	src := `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><docTitle><text>Same</text></docTitle></ncx>`

	d, err := ncx.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}

	out, err := d.Apply(&[]string{"Same"}[0], nil)
	if err != nil {
		t.Fatal(err)
	}

	if out != nil {
		t.Error("unchanged should return nil")
	}
}
