package pdf_test

import (
	"errors"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

// Each refusal the README lists under ErrUneditable is the file's doing, so
// no value the caller sets avoids it.
func TestSaveRefusalsAreUneditable(t *testing.T) {
	for name, d := range map[string]doc{
		"signed":    {objs: append(objects("/AcroForm 4 0 R", "", nil), "<</SigFlags 1>>"), trailer: "/Info 2 0 R"},
		"certified": {objs: objects("/Perms<<>>", "", nil), trailer: "/Info 2 0 R"},
		"bad xmp":   {objs: objects("", "", []byte("<x:xmpmeta")), trailer: "/Info 2 0 R"},
		"lzw xmp":   {objs: append(objects("/Metadata 4 0 R", "", nil), streamObj("/Filter/LZWDecode", []byte("x"))), trailer: "/Info 2 0 R"},
	} {
		b := open(t, write(t, d.bytes()))

		b.Title = "x"
		if err := b.Save(); !errors.Is(err, pdf.ErrUneditable) {
			t.Errorf("%s: Save err = %v, want ErrUneditable", name, err)
		}
	}
}
