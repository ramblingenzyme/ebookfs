package ocf_test

import (
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/ocf"
)

func TestNewContainerValid(t *testing.T) {
	container := `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`

	c, err := ocf.NewContainer(strings.NewReader(container))
	if err != nil {
		t.Fatal(err)
	}

	paths := c.PackagePaths()
	if len(paths) != 1 || paths[0] != "OEBPS/content.opf" {
		t.Errorf("paths = %v", paths)
	}
}

func TestNewContainerInvalid(t *testing.T) {
	_, err := ocf.NewContainer(strings.NewReader("not xml"))
	if err == nil {
		t.Error("expected error")
	}
}
