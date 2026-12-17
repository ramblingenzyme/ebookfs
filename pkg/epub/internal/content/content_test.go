package content_test

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/content"
)

func TestFitCoverNoImage(t *testing.T) {
	page := `<?xml version="1.0"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<body><p>No images here</p></body>
</html>`
	p, _ := content.Parse([]byte(page), "ch1.xhtml")

	out, err := p.FitCover("cover.jpg", 600, 800)
	if err != nil {
		t.Fatal(err)
	}

	if out != nil {
		t.Error("page with no cover image should return nil")
	}
}
