package kosync_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/kosync"
)

// patternFile returns the synthetic test file P(n) from spec §8.6.
// Byte at index i is (i * 31 + (i >> 8)) mod 256.
func patternFile(n int) []byte {
	b := make([]byte, n)
	for i := range n {
		b[i] = byte((i*31 + (i >> 8)) % 256)
	}

	return b
}

// Golden vectors from spec §8.6, matching KOReader's partial_md5_checksum.
func TestPartialMD5GoldenVectors(t *testing.T) {
	tests := []struct {
		size   int
		expect string
	}{
		{500, "21f0df72cce9bc7da8dae2512ee5feed"},
		{1024, "f4cd1641040a17288bb6104d9e66bdb5"},
		{1025, "170a888db01c00d8fc3e5d8d84de5838"},
		{2048, "d0e59a0c7b893c3b8d6a9bddbd64e631"},
		{3000, "d0e59a0c7b893c3b8d6a9bddbd64e631"}, // same as P(2048) per spec §8.5
		{200000, "1784b150454ef4cf6780ceb94af0386f"},
		{1050000, "0fca5c751677ecbc2dcfe80ea75ace32"},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("P(%d)", tt.size), func(t *testing.T) {
			data := patternFile(tt.size)

			got, err := kosync.PartialMD5(bytes.NewReader(data), int64(tt.size))
			if err != nil {
				t.Fatalf("PartialMD5: %v", err)
			}

			if got != tt.expect {
				t.Errorf("got %s, want %s", got, tt.expect)
			}
		})
	}
}

// All 12 samples over the sparse file S from spec §8.6, kept sparse on disk so
// the test does not allocate a gigabyte.
func TestPartialMD5SparseFile(t *testing.T) {
	const size = 1073742848

	f, err := os.CreateTemp(t.TempDir(), "sparse-*")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}

	for _, off := range []int64{
		0, 1024, 4096, 16384, 65536, 262144,
		1048576, 4194304, 16777216, 67108864, 268435456, 1073741824,
	} {
		if _, err := f.WriteAt([]byte(fmt.Sprintf("%016d", off)), off); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}

	got, err := kosync.PartialMD5(f, size)
	if err != nil {
		t.Fatalf("PartialMD5: %v", err)
	}

	if want := "266ff27c24919f4cec96f90f9b3231ca"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// The i=-1 term gives offset 0, which spec §8.3 takes from LuaJIT's 32-bit
// shift masking.
func TestPartialMD5FirstOffsetIsZero(t *testing.T) {
	data1 := patternFile(2048)
	data2 := patternFile(2048)
	data2[0] = 0xFF

	h1, err := kosync.PartialMD5(bytes.NewReader(data1), 2048)
	if err != nil {
		t.Fatal(err)
	}

	h2, err := kosync.PartialMD5(bytes.NewReader(data2), 2048)
	if err != nil {
		t.Fatal(err)
	}

	if h1 == h2 {
		t.Error("hashes should differ when byte 0 differs")
	}
}

func TestPartialMD5EmptyFile(t *testing.T) {
	got, err := kosync.PartialMD5(bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}

	if want := "d41d8cd98f00b204e9800998ecf8427e"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

type failingReaderAt struct{}

func (failingReaderAt) ReadAt([]byte, int64) (int, error) {
	return 0, errors.New("read failed")
}

func TestPartialMD5ReturnsReadError(t *testing.T) {
	_, err := kosync.PartialMD5(failingReaderAt{}, 2048)
	if err == nil {
		t.Fatal("PartialMD5 returned a hash after a read error")
	}
}

// The request log reports the status the handler wrote, not the 200 a
// ResponseWriter assumes.
func TestRequestLogRecordsTheStatus(t *testing.T) {
	var logs bytes.Buffer

	defer slog.SetDefault(slog.Default())

	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))

	req := httptest.NewRequest(http.MethodGet, "/users/auth", nil)
	req.Header.Set("Accept", "application/vnd.koreader.v1+json")
	req.Header.Set("X-Auth-User", "wrong")

	kosync.NewHandler(nil, nil, kosync.Config{Username: "u", PasswordHash: "x"}).ServeHTTP(httptest.NewRecorder(), req)

	if !strings.Contains(logs.String(), `"status":401`) {
		t.Errorf("request log lacks status 401:\n%s", logs.String())
	}
}
