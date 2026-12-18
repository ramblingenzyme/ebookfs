package epub

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // for image.DecodeConfig
	_ "image/png"  // for image.DecodeConfig
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ramblingenzyme/ebookfs/internal/atomicfs"
	"github.com/ramblingenzyme/ebookfs/internal/xml"
	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/content"
	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/ncx"
	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/ocf"
	"github.com/ramblingenzyme/ebookfs/pkg/epub/internal/opf"
)

var (
	// ErrNoCover is returned by Cover and SetCover when the book has no cover
	// image.
	ErrNoCover = errors.New("no cover in epub")
	// ErrUneditable wraps a refusal the file itself causes, such as a
	// signature or an encrypted entry. No value the caller passes avoids it.
	ErrUneditable = errors.New("refusing to edit")
	// ErrInvalidValue wraps a refusal of a value the caller passed, such as a
	// character XML 1.0 cannot represent. A different value can succeed.
	ErrInvalidValue = errors.New("value cannot be written")
)

// SetCover replaces the cover image at the next Save. The new image is written
// over the existing cover entry, since the manifest keeps pointing at it. So
// the image must be in the same format, and a book with no cover cannot be
// given one.
func (b *Book) SetCover(img []byte) error {
	if b.coverPath == "" {
		return ErrNoCover
	}

	want := coverFormat(b.coverPath)
	if want == "" {
		return fmt.Errorf("%w: cover format not replaceable in place: %s", ErrUneditable, b.coverPath)
	}

	_, got, err := image.DecodeConfig(bytes.NewReader(img))
	if err != nil {
		return fmt.Errorf("%w: cover data is not a valid PNG or JPEG image: %w", ErrInvalidValue, err)
	}

	if got != want {
		return fmt.Errorf("%w: cover image is %s but the epub's cover entry %q is %s; a matching format is required (no transcoding)", ErrInvalidValue, got, b.coverPath, want)
	}

	if !b.has(b.coverPath) {
		return fmt.Errorf("cover not found in epub: %s", b.coverPath)
	}

	b.cover = img

	return nil
}

// SaveTempPattern names the temporary file Save builds beside the original, in
// os.CreateTemp form. A crash during Save leaves one behind.
const SaveTempPattern = ".epub-save-*.tmp"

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
	if b.File == nil || b.pkg == nil {
		return errors.New("epub: Save on a Book that was not opened")
	}

	replace, err := b.stage()
	if err != nil {
		return err
	}

	if len(replace) == 0 {
		return nil
	}

	return b.rewrite(replace)
}

// stage returns the entries Save must replace. Every refusal happens here,
// before anything is written.
func (b *Book) stage() (map[string][]byte, error) {
	// Refused whatever the edit touches; adrs/0023-refuse-signed-epub.md says why.
	if b.has(ocf.SignaturesPath) {
		return nil, fmt.Errorf("%w: the epub is signed (%s) and an edit would invalidate the signature", ErrUneditable, ocf.SignaturesPath)
	}

	enc, err := b.a.readEncryption()
	if err != nil {
		return nil, err
	}

	replace := make(map[string][]byte, 3)
	if b.cover != nil {
		if err := b.stageCover(enc, replace); err != nil {
			return nil, err
		}
	}

	if m := b.moved(); m.changed() {
		if err := b.stageMetadata(enc, m, replace); err != nil {
			return nil, err
		}
	}

	return replace, nil
}

// stageCover replaces the cover image and refits the page that shows it.
func (b *Book) stageCover(enc *ocf.EncryptionInfo, replace map[string][]byte) error {
	if enc.IsEncrypted(b.coverPath) {
		return fmt.Errorf("%w: cover %s is encrypted", ErrUneditable, b.coverPath)
	}

	replace[b.coverPath] = b.cover

	cfg, _, err := image.DecodeConfig(bytes.NewReader(b.cover))
	if err != nil {
		return err
	}

	return b.refitCoverPage(enc, cfg.Width, cfg.Height, replace)
}

// stageMetadata rewrites the package document for the fields m names, and the
// NCX beside it.
func (b *Book) stageMetadata(enc *ocf.EncryptionInfo, m moved, replace map[string][]byte) error {
	if err := b.representable(m); err != nil {
		return err
	}

	if enc.IsEncrypted(b.PackagePath()) {
		return fmt.Errorf("%w: package document %q is encrypted", ErrUneditable, b.PackagePath())
	}

	out, err := b.pkg.Apply(func(d *opf.Package) { b.write(d, m) })
	if err != nil {
		return err
	}

	if out != nil {
		replace[b.PackagePath()] = out
	}

	return b.syncNCX(enc, m, replace)
}

// representable refuses a changed field holding a character XML 1.0 cannot
// represent. Only the changed fields are checked, so a value a file already
// carries does not block an unrelated edit.
func (b *Book) representable(m moved) error {
	for _, f := range []struct {
		changed bool
		field   string
		values  []string
	}{
		{m.title, "title", []string{b.Title}},
		{m.sortTitle, "sort title", []string{b.SortTitle}},
		{m.description, "description", []string{b.Description}},
		{m.language, "language", []string{b.Language}},
		{m.publisher, "publisher", []string{b.Publisher}},
		{m.rights, "rights", []string{b.Rights}},
		{m.authors, "author", authorValues(b.Authors)},
		{m.series, "series", seriesValues(b.Series)},
		{m.subjects, "subject", b.Subjects},
		{m.contributors, "contributor", contributorValues(b.Contributors)},
	} {
		if !f.changed {
			continue
		}

		for _, v := range f.values {
			if !xml.Representable(v) {
				return fmt.Errorf("%w: %s %q holds a character XML 1.0 cannot represent", ErrInvalidValue, f.field, v)
			}
		}
	}

	return nil
}

func authorValues(as []Author) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Name, a.SortName)
	}

	return out
}

func seriesValues(s *Series) []string {
	if s == nil {
		return nil
	}

	return []string{s.Name, s.Index}
}

func contributorValues(cs []Contributor) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Name, c.Role)
	}

	return out
}

// moved records which fields changed since Open. write and changed both read
// it, so they always agree.
type moved struct {
	title, sortTitle, description, language, authors, series bool
	publisher, rights, subjects, contributors                bool
}

func (b *Book) moved() moved {
	o := b.orig

	return moved{
		title:        b.Title != o.Title,
		sortTitle:    b.SortTitle != o.SortTitle,
		description:  b.Description != o.Description,
		language:     b.Language != o.Language,
		authors:      !slices.Equal(b.Authors, o.Authors),
		series:       !sameSeries(b.Series, o.Series),
		publisher:    b.Publisher != o.Publisher,
		rights:       b.Rights != o.Rights,
		subjects:     !slices.Equal(b.Subjects, o.Subjects),
		contributors: !slices.Equal(b.Contributors, o.Contributors),
	}
}

// changed compares m to the zero value, so a field added to moved needs no
// change here.
func (m moved) changed() bool { return m != moved{} }

func sameSeries(a, c *Series) bool {
	if a == nil || c == nil {
		return a == c
	}

	return *a == *c
}

// write calls the package document's setters for the fields m names. It runs
// inside Apply, which compares the document before and after to decide whether
// to update dcterms:modified (§5.5.5).
func (b *Book) write(d *opf.Package, m moved) {
	for _, f := range []struct {
		changed bool
		set     func()
	}{
		// opf.Package.SetTitle says why the sort title is always passed, but
		// the title only when it changed.
		{m.title || m.sortTitle, func() { d.SetTitle(b.changedTitle(m), &b.SortTitle) }},
		{m.description, func() { d.SetDescription(b.Description) }},
		{m.language, func() { d.SetLanguage(b.Language) }},
		{m.authors, func() { d.SetAuthors(opfAuthors(b.Authors)) }},
		{m.series, func() { d.SetSeries((*opf.Series)(b.Series)) }},
		{m.publisher, func() { d.SetPublisher(b.Publisher) }},
		{m.rights, func() { d.SetRights(b.Rights) }},
		{m.subjects, func() { d.SetSubjects(b.Subjects) }},
		{m.contributors, func() { d.SetContributors(opfContributors(b.Contributors)) }},
	} {
		if f.changed {
			f.set()
		}
	}
}

// changedTitle is the title when m changes it, and nil otherwise.
func (b *Book) changedTitle(m moved) *string {
	if m.title {
		return &b.Title
	}

	return nil
}

// Author, Contributor and Series match opf's types field for field, so they
// convert directly, and a field added to only one side stops this compiling.
func opfAuthors(as []Author) []opf.Author {
	out := make([]opf.Author, len(as))
	for i, a := range as {
		out[i] = opf.Author(a)
	}

	return out
}

func opfContributors(cs []Contributor) []opf.Contributor {
	out := make([]opf.Contributor, len(cs))
	for i, c := range cs {
		out[i] = opf.Contributor(c)
	}

	return out
}

// refitCoverPage updates the page that displays the cover to the new image's
// dimensions; package content says why. A candidate page counts only if it
// references the cover image, so a page that cannot be parsed is skipped.
func (b *Book) refitCoverPage(enc *ocf.EncryptionInfo, width, height int, replace map[string][]byte) error {
	for _, entry := range b.pkg.CoverPages(path.Dir(b.PackagePath())) {
		if !b.has(entry) || enc.IsEncrypted(entry) {
			continue
		}

		data, err := b.ReadEntry(entry)
		if err != nil {
			return err
		}

		page, err := content.Parse(data, entry)
		if err != nil {
			continue
		}

		out, err := page.FitCover(b.coverPath, width, height)
		if err != nil {
			return err
		}

		if out != nil {
			replace[entry] = out
			return nil
		}
	}

	return nil
}

// syncNCX keeps the NCX's title and authors in step; package ncx says why.
//
// An NCX that is encrypted or cannot be parsed is skipped rather than failing
// the edit. The package document is the authoritative metadata, and failing
// would leave a book with a broken NCX impossible to edit.
func (b *Book) syncNCX(enc *ocf.EncryptionInfo, m moved, replace map[string][]byte) error {
	if !m.title && !m.authors {
		return nil
	}

	entry := b.pkg.NCXPath(path.Dir(b.PackagePath()))
	if entry == "" || !b.has(entry) || enc.IsEncrypted(entry) {
		return nil
	}

	data, err := b.ReadEntry(entry)
	if err != nil {
		return err
	}
	// Logged, not returned: the edit succeeds, and this is the only notice that
	// the NCX is now out of date.
	doc, err := ncx.Parse(data)
	if err != nil {
		slog.Warn("epub: skipping unreadable NCX; its title and authors will not match the package document",
			"entry", entry, "error", err)

		return nil
	}

	title, names := b.ncxChanges(m)

	out, err := doc.Apply(title, names)
	if err != nil {
		return err
	}

	if out != nil {
		replace[entry] = out
	}

	return nil
}

// ncxChanges returns the title and author names the NCX takes, each nil when
// m leaves it unchanged.
func (b *Book) ncxChanges(m moved) (title *string, names []string) {
	title = b.changedTitle(m)
	if m.authors {
		names = make([]string, len(b.Authors))
		for i, a := range b.Authors {
			names[i] = a.Name
		}
	}

	return title, names
}

// rewrite follows calibre's safe_replace. It:
//   - writes a conforming mimetype first, as writeMimetype says;
//   - fails if a key in replace matches no entry, rather than silently
//     dropping the edit.
func (b *Book) rewrite(replace map[string][]byte) error {
	dir := filepath.Dir(b.path)

	tmp, err := os.CreateTemp(dir, SaveTempPattern)
	if err != nil {
		return err
	}

	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	defer tmp.Close()

	fi, err := b.f.Stat()
	if err != nil {
		return err
	}

	if err := tmp.Chmod(fi.Mode().Perm()); err != nil {
		return err
	}

	zw := zip.NewWriter(tmp)
	defer zw.Close()

	if err := b.a.writeTo(zw, replace); err != nil {
		return err
	}

	if err := zw.Close(); err != nil {
		return err
	}

	if err := tmp.Sync(); err != nil {
		return err
	}

	if err := tmp.Close(); err != nil {
		return err
	}

	// Opened before the original is touched, so a zip that will not read back
	// or a package document that will not parse fails here, and the original
	// survives.
	next, err := Open(tmpPath)
	if err != nil {
		return fmt.Errorf("rewritten epub failed validation: %w", err)
	}

	if err := atomicfs.Rename(tmpPath, b.path); err != nil {
		next.Close()
		return err
	}

	// The open handle follows the file through the rename, so next reads the
	// new file under the original path. b takes the handle over, so it is not
	// closed here.
	next.path = b.path
	b.File.Close()
	*b = *next

	return nil
}

// coverFormat allows only JPEG and PNG, as calibre does.
func coverFormat(coverPath string) string {
	switch strings.ToLower(path.Ext(coverPath)) {
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".png":
		return "png"
	default:
		return ""
	}
}
