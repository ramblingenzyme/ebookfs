// What a served book costs in memory, since every book in the library holds a
// BookDir and its child files for the process lifetime. Reports a fixed-size
// breakdown via unsafe.Sizeof, then measures real allocation at 100, 1000 and
// 10000 books, with and without a cover, separating the marginal cost of the
// BookDir from the *library.Book it wraps.
//
// A benchmark rather than a test: it asserts nothing and fails nothing. Run it
// with -bench and read the log lines when the per-book cost matters.

package book

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"github.com/ramblingenzyme/go9p/fs"
	"github.com/ramblingenzyme/go9p/proto"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/libtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// representativeSeed gives a book whose field sizes match a realistic library
// entry: ~40-char title, one author with sort name, a series, three tags, two
// identifiers and a ~300-char description. The id is baked into the title so
// each book's backing strings are distinct (no interning hiding real per-book
// cost).
func representativeSeed(b *testing.B, id int64, withCover bool) libtest.Seed {
	title := fmt.Sprintf("The Left Hand of Darkness Volume %d", id)
	desc := "A linguist negotiates a diplomatic mission to the planet Winter, " +
		"whose inhabitants can change sex at will. A study of gender, loyalty, " +
		"and otherness, and one of the foundational works of modern science " +
		"fiction. Winner of the Hugo and Nebula awards."
	pkg := epubtest.Pkg{Meta: epubtest.Metas(
		`<dc:title id="t">`+title+`</dc:title>`,
		`<meta refines="#t" property="file-as">`+title+`</meta>`,
		`<dc:creator id="c1">Ursula K. Le Guin</dc:creator>`,
		`<meta refines="#c1" property="file-as">Le Guin, Ursula K</meta>`,
		`<dc:date>1969-03-01</dc:date>`,
		`<dc:description>`+desc+`</dc:description>`,
		`<dc:identifier id="pub-id">urn:uuid:a1b2c3d4-e5f6-7890-abcd-ef1234567890</dc:identifier>`,
		`<dc:identifier id="isbn">urn:isbn:9780441478125</dc:identifier>`,
		epubtest.Collection("s", "Hainish Cycle", "series", "1"),
	)}

	if !withCover {
		pkg.Manifest = epubtest.ChapterOnlyManifest
	}

	return libtest.Seed{
		ID:   id,
		Tags: []string{"sci-fi", "classic", "feminist"},
		Epub: epubtest.Zip(b, epubtest.BaseEntries(pkg.EPUB3())),
	}
}

// representativeLibrary holds books 1 to n built by representativeSeed.
func representativeLibrary(b *testing.B, n int, withCover bool) *library.Library {
	seeds := make([]libtest.Seed, n)
	for i := range seeds {
		seeds[i] = representativeSeed(b, int64(i+1), withCover)
	}

	return libtest.OpenWith(b, seeds...)
}

// settleGC runs enough GC cycles to drive HeapAlloc to a stable floor. One
// runtime.GC() sweeps, but finalizers and mcache flushing can leave a tail of
// not-yet-reclaimable bytes; looping until the number stops moving is the only
// way to get a reproducible baseline.
func settleGC() uint64 {
	var prev, cur runtime.MemStats

	runtime.GC()
	runtime.ReadMemStats(&prev)

	for range 10 {
		runtime.GC()
		runtime.ReadMemStats(&cur)

		if cur.HeapAlloc == prev.HeapAlloc {
			return cur.HeapAlloc
		}

		prev = cur
	}

	return cur.HeapAlloc
}

// measureBooksOnly returns the per-book heap cost of fetching books 1 to n with
// no 9P tree, measured as an independent experiment from a settled baseline.
func measureBooksOnly(b *testing.B, lib *library.Library, n int) float64 {
	settleGC()

	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	books := make([]*library.Book, 0, n)
	for id := int64(1); id <= int64(n); id++ {
		books = append(books, libtest.Get(b, lib, id))
	}

	after := settleGC()

	runtime.KeepAlive(books)

	return float64(int64(after)-int64(before.HeapAlloc)) / float64(n)
}

// measureBooksWithDirs returns the per-book heap cost of fetching books 1 to n
// AND building n BookDirs wrapping them. Like measureBooksOnly, measured independently from
// a settled baseline so the delta between the two functions is the BookDir
// tree cost, uncontaminated by garbage from the other phase.
func measureBooksWithDirs(b *testing.B, lib *library.Library, n int) float64 {
	f, _ := fs.NewFS("glenda", "glenda", 0o555, fs.IgnorePermissions())
	noEdit := func(int64, library.Edits) (*library.Book, error) { return nil, nil }

	settleGC()

	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	dirs := make([]*BookDir, 0, n)
	for id := int64(1); id <= int64(n); id++ {
		dirs = append(dirs, NewBookDir(f, nil, noEdit, libtest.Get(b, lib, id)))
	}

	after := settleGC()

	runtime.KeepAlive(dirs)

	return float64(int64(after)-int64(before.HeapAlloc)) / float64(n)
}

func BenchmarkBookDirMemoryFootprint(b *testing.B) {
	b.Logf("unsafe.Sizeof breakdown (fixed struct size, excludes heap-pointed data):")
	b.Logf("  proto.Qid       = %d B", unsafe.Sizeof(proto.Qid{}))
	b.Logf("  proto.Stat      = %d B", unsafe.Sizeof(proto.Stat{}))
	b.Logf("  fs.StaticDir    = %d B", unsafe.Sizeof(fs.StaticDir{}))
	b.Logf("  fs.BaseFile     = %d B", unsafe.Sizeof(fs.BaseFile{}))
	b.Logf("  fs.StaticFile   = %d B", unsafe.Sizeof(fs.StaticFile{}))
	b.Logf("  fieldFile       = %d B", unsafe.Sizeof(fieldFile{}))
	b.Logf("  contentFile        = %d B", unsafe.Sizeof(contentFile{}))
	b.Logf("  coverFile       = %d B", unsafe.Sizeof(coverFile{}))
	b.Logf("  library.Book      = %d B", unsafe.Sizeof(library.Book{}))
	b.Logf("  BookDir         = %d B", unsafe.Sizeof(BookDir{}))
	b.Logf("")

	const most = 10000

	libs := map[bool]*library.Library{
		false: representativeLibrary(b, most, false),
		true:  representativeLibrary(b, most, true),
	}

	for _, n := range []int{100, 1000, most} {
		for _, withCover := range []bool{false, true} {
			perBook := measureBooksOnly(b, libs[withCover], n)
			perTotal := measureBooksWithDirs(b, libs[withCover], n)
			perDir := perTotal - perBook
			b.Logf("N=%-6d cover=%-5v  per-book=%5.0f B  per-BookDir(marginal)=%5.0f B  total/book=%5.0f B",
				n, withCover, perBook, perDir, perTotal)
		}
	}

	b.Logf("")
	b.Logf("Projections (per-book + per-BookDir), linear extrapolation from N=10000 with cover:")

	perBook := measureBooksOnly(b, libs[true], most)
	perTotal := measureBooksWithDirs(b, libs[true], most)
	perDir := perTotal - perBook
	b.Logf("  baseline: per-book=%.0f B  per-BookDir(marginal)=%.0f B  total/book=%.0f B",
		perBook, perDir, perTotal)

	for _, k := range []int{1000, 5000, 10000, 50000, 100000} {
		b.Logf("  %6d books  →  %7.1f MiB  (%5.0f B/book × %d)",
			k, float64(k)*perTotal/1024/1024, perTotal, k)
	}
}
