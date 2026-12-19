package epub

import (
	"archive/zip"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/internal/xmltree"
)

const (
	signaturesName = "META-INF/signatures.xml"
	encryptionName = "META-INF/encryption.xml"
)

// Font obfuscation (OCF 3.3 §4.4, and Adobe's older scheme) shares
// encryption.xml with real encryption but protects nothing, so an obfuscated
// entry may be rewritten.
var obfuscation = map[string]bool{
	"http://www.idpf.org/2008/embedding": true,
	"http://ns.adobe.com/pdf/enc#RC":     true,
}

// Save writes the fields that changed since Open, and any cover set by
// SetCover. If nothing changed, the file is not touched, and §5.5.5's
// dcterms:modified is not updated.
//
// The write is atomic. Save builds a SaveTempPattern file next to the
// original, checks that it opens as an epub, then renames it over the
// original. If any step fails, the original is unchanged.
//
// After Save, the Book reads from the new file, and a later Save compares
// against the values just written.
func (b *Book) Save() error {
	if b.File == nil || b.closed {
		return fmt.Errorf("saving: %w", ErrClosed)
	}

	var changed []field

	for _, f := range fields {
		if f.differs(&b.saved, &b.Metadata) {
			changed = append(changed, f)
		}
	}

	if len(changed) == 0 && b.newCover == nil {
		return nil
	}

	if err := b.save(changed); err != nil {
		return fmt.Errorf("saving %s: %w", b.path, err)
	}

	return b.load()
}

func (b *Book) save(changed []field) error {
	for _, f := range changed {
		for _, v := range f.values(&b.Metadata) {
			if err := xmltree.CheckText(v); err != nil {
				return fmt.Errorf("%w: %w", ErrInvalidValue, err)
			}
		}
	}

	// adrs/0023-refuse-signed-epub.md
	if b.has(signaturesName) {
		return fmt.Errorf("%w: signed, and a rewrite would break the signature", ErrUneditable)
	}

	encrypted, err := b.encrypted()
	if err != nil {
		return err
	}

	edits, err := b.edits(changed, func(name string) bool { return encrypted[name] })
	if err != nil {
		return err
	}

	return b.replace(edits)
}

// edits returns the new contents of each entry the save rewrites.
func (b *Book) edits(changed []field, encrypted func(string) bool) (map[string][]byte, error) {
	p, err := b.parsePackage()
	if err != nil {
		return nil, err
	}

	out := map[string][]byte{}

	if len(changed) > 0 {
		if err := b.metadataEdits(p, changed, encrypted, out); err != nil {
			return nil, err
		}
	}

	if b.newCover != nil {
		if encrypted(b.cover.path) {
			return nil, fmt.Errorf("%w: cover %s is encrypted", ErrUneditable, b.cover.path)
		}

		out[b.cover.path] = b.newCover

		if name, page, ok := b.refitCoverPage(p, encrypted); ok {
			out[name] = page
		}
	}

	return out, nil
}

func (b *Book) metadataEdits(p *pkgDoc, changed []field, encrypted func(string) bool, out map[string][]byte) error {
	if encrypted(b.pkg) {
		return fmt.Errorf("%w: %s is encrypted", ErrUneditable, b.pkg)
	}

	for _, f := range changed {
		f.write(p, &b.Metadata)
	}

	if p.epub3() {
		p.touchModified(time.Now())
	}

	data, err := p.doc.WriteToBytes()
	if err != nil {
		return err
	}

	out[b.pkg] = data

	title := b.saved.Title != b.Title
	authors := !slices.EqualFunc(b.saved.Authors, b.Authors, func(x, y Author) bool { return x.Name == y.Name })

	if title || authors {
		if name, data, ok := b.syncNCX(p, title, authors, encrypted); ok {
			out[name] = data
		}
	}

	return nil
}

// encrypted returns the entries encryption.xml (OCF 3.3 §4.2.6.3.2) marks
// as encrypted, other than by font obfuscation. Each is listed under its
// percent-decoded name and as written.
func (b *Book) encrypted() (map[string]bool, error) {
	if !b.has(encryptionName) {
		return nil, nil
	}

	data, err := b.read(encryptionName, maxEntrySize)
	if err != nil {
		return nil, err
	}

	doc, err := xmltree.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %s cannot be read, so which entries it protects is unknown: %w", ErrUneditable, encryptionName, err)
	}

	out := map[string]bool{}

	for _, ed := range doc.FindElements("//EncryptedData") {
		method := ed.FindElement("EncryptionMethod")
		ref := ed.FindElement("CipherData/CipherReference")

		if ref == nil || method != nil && obfuscation[collapse(xmltree.Attr(method, "", "Algorithm"))] {
			continue
		}

		for _, name := range entryNames(collapse(xmltree.Attr(ref, "", "URI"))) {
			out[name] = true
		}
	}

	return out, nil
}

func (b *Book) replace(edits map[string][]byte) error {
	fi, err := os.Stat(b.path)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(b.path), SaveTempPattern)
	if err != nil {
		return err
	}

	defer os.Remove(tmp.Name())

	err = b.writeArchive(tmp, edits)
	if err == nil {
		err = tmp.Chmod(fi.Mode().Perm())
	}

	if err == nil {
		err = tmp.Sync()
	}

	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}

	if err != nil {
		return err
	}

	check, err := Open(tmp.Name())
	if err != nil {
		return fmt.Errorf("the rewritten epub does not open: %w", err)
	}

	check.Close()

	if err := atomicfs.Rename(tmp.Name(), b.path); err != nil {
		return err
	}

	return b.reopen()
}

// writeArchive copies every entry, raw, except the first of each name in
// edits, which it rewrites with the original's method and time. mimetype is
// written first, stored, with no extra field, as OCF 3.3 §4.3.3 requires.
func (b *Book) writeArchive(w io.Writer, edits map[string][]byte) error {
	zw := zip.NewWriter(w)

	if err := writeMimetype(zw); err != nil {
		return err
	}

	done := map[string]bool{}

	for _, f := range b.zip.File {
		data, edited := edits[f.Name]

		switch {
		case f.Name == mimetypeName:
		case !edited || done[f.Name]:
			if err := zw.Copy(f); err != nil {
				return err
			}
		default:
			done[f.Name] = true
			if err := writeEntry(zw, f, data); err != nil {
				return err
			}
		}
	}

	return zw.Close()
}

func writeEntry(zw *zip.Writer, f *zip.File, data []byte) error {
	w, err := zw.CreateHeader(&zip.FileHeader{
		Name: f.Name, Comment: f.Comment, Method: f.Method, Modified: f.Modified,
		ExternalAttrs: f.ExternalAttrs, CreatorVersion: f.CreatorVersion, NonUTF8: f.NonUTF8,
	})
	if err != nil {
		return err
	}

	_, err = w.Write(data)

	return err
}

// writeMimetype writes raw, since a stored entry from CreateHeader gets a
// data descriptor. It has no modification time, which would need an extra
// field.
func writeMimetype(zw *zip.Writer) error {
	data := []byte(epubMimetype)
	h := &zip.FileHeader{
		Name: mimetypeName, Method: zip.Store, CRC32: crc32.ChecksumIEEE(data),
		CompressedSize64: uint64(len(data)), UncompressedSize64: uint64(len(data)),
	}

	w, err := zw.CreateRaw(h)
	if err != nil {
		return err
	}

	_, err = w.Write(data)

	return err
}
