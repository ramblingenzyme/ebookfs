// Package util must not import library. Packages under library have white-box
// tests that import this one, so a library import here is a test-time cycle.
package util

import (
	"errors"
	"testing"

	"github.com/ramblingenzyme/go9p/fs"
)

func NewTestFS(t *testing.T) *fs.FS {
	t.Helper()

	f, _ := fs.NewFS("glenda", "glenda", 0o555, fs.IgnorePermissions())

	return f
}

var ErrTest = errors.New("test error")
