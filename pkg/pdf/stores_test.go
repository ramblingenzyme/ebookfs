package pdf_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

// The README's Writing section: every field goes to each store that
// disagrees. The dictionary is newer, so its title wins the read, and an
// unrelated edit writes that title into the packet too.
func TestSaveSyncsTheOlderStore(t *testing.T) {
	xmp := packet(`<dc:title>Older</dc:title><xmp:MetadataDate>2020-01-01T00:00:00Z</xmp:MetadataDate>`)
	data := doc{objs: objects("", "/Title (Newer)/ModDate (D:20240101000000Z)", xmp), trailer: "/Info 2 0 R"}.bytes()
	p := write(t, data)

	b := open(t, p)
	b.Publisher = "Pub"

	epubtest.Must(t, b.Save())

	saved, err := os.ReadFile(p)
	epubtest.Must(t, err)

	if tail := saved[len(data):]; !bytes.Contains(tail, []byte(">Newer<")) || bytes.Contains(tail, []byte("Older")) {
		t.Errorf("the packet kept the older title:\n%s", tail)
	}
}
