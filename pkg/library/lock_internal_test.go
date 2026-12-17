package library

import (
	"fmt"
	"syscall"
	"testing"
)

// NFSv3 without lockd answers flock with ENOLCK. Open warns and carries on
// unlocked for that and the other no-flock errors, and fails on anything else.
func TestWarnLockUnsupported(t *testing.T) {
	for err, want := range map[error]bool{
		syscall.ENOLCK:                          true,
		syscall.EOPNOTSUPP:                      true,
		fmt.Errorf("flock: %w", syscall.ENOLCK): true,
		syscall.EIO:                             false,
		syscall.EWOULDBLOCK:                     false,
	} {
		if got := warnLockUnsupported("lock", err); got != want {
			t.Errorf("%v: %v, want %v", err, got, want)
		}
	}
}
