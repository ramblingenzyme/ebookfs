package pdf_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

// §7.3.4.2: a literal string escapes its parentheses and backslashes. Writing
// printable ASCII, space included, as a literal is ours.
func TestSpecLiteralStringEscapes(t *testing.T) {
	p := write(t, doc{objs: objects("", "", nil)}.bytes())

	b := open(t, p)
	b.Title = `a (b) \ c)`
	epubtest.Must(t, b.Save())

	data, err := os.ReadFile(p)
	epubtest.Must(t, err)

	if !bytes.Contains(data, []byte(`/Title (a \(b\) \\ c\))`)) {
		t.Error("the title is not an escaped literal string")
	}

	if got := open(t, p).Title; got != `a (b) \ c)` {
		t.Errorf("Title = %q", got)
	}
}
