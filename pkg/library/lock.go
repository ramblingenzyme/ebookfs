package library

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

const lockFileName = ".lock"

// acquireLock opens <root>/.lock and takes an exclusive flock.
// Returns the file handle, which must be kept open to hold the lock.
// If another process holds the lock, returns ErrLibraryLocked.
// If the filesystem has no flock, logs an error and returns the file unlocked.
func acquireLock(root string) (*os.File, error) {
	path := filepath.Join(root, lockFileName)

	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if warnLockUnsupported(path, err) {
			return f, nil
		}

		f.Close()

		if errors.Is(err, syscall.EWOULDBLOCK) {
			holder := readLockHolder(path)
			return nil, fmt.Errorf("%w: %s", ErrLibraryLocked, holder)
		}

		return nil, fmt.Errorf("flock lock file: %w", err)
	}

	writeLockHolder(f)

	if err := selfTestFlock(path); err != nil {
		f.Close()
		return nil, err
	}

	return f, nil
}

// selfTestFlock opens a second fd and tries to lock it. If the second lock
// succeeds, or if flock returns ENOLCK/ENOTSUP/EOPNOTSUPP, the filesystem
// doesn't enforce locks, so it warns and continues. Other errors fail Open.
func selfTestFlock(path string) error {
	fd2, err := os.OpenFile(path, os.O_RDWR, 0o644)
	if err != nil {
		return fmt.Errorf("self-test: open second fd: %w", err)
	}
	defer fd2.Close()

	err = syscall.Flock(int(fd2.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	switch {
	case err == nil:
		_ = syscall.Flock(int(fd2.Fd()), syscall.LOCK_UN)

		slog.Error("flock is not enforced on this filesystem; a second instance could corrupt the library",
			"path", path)

		return nil
	case errors.Is(err, syscall.EWOULDBLOCK):
		return nil
	case warnLockUnsupported(path, err):
		return nil
	default:
		return fmt.Errorf("self-test: flock: %w", err)
	}
}

// warnLockUnsupported logs and reports true if err means the filesystem has no
// flock, as on NFSv3 without lockd.
func warnLockUnsupported(path string, err error) bool {
	unsupported := errors.Is(err, syscall.ENOLCK) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP)
	if unsupported {
		slog.Error("flock is not supported on this filesystem; a second instance could corrupt the library",
			"path", path, "error", err)
	}

	return unsupported
}

// readLockHolder reads the lock file content, which is "<hostname>:<pid>".
func readLockHolder(path string) string {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return "unknown (lock file empty or unreadable)"
	}

	return string(data)
}

// writeLockHolder writes "<hostname>:<pid>" to the lock file. The flock is
// already held, so only the winner writes. Best-effort: if the write fails,
// the lock still works; the PID is informational for the next acquirer.
func writeLockHolder(f *os.File) {
	host, _ := os.Hostname()
	content := fmt.Sprintf("%s:%d", host, os.Getpid())

	if err := f.Truncate(0); err != nil {
		return
	}

	_, _ = f.WriteAt([]byte(content), 0)
}

// keyedMutex hands out one mutex per int64 key, created lazily on first use.
// Entries are never freed. The keys are book ids, so the map is bounded by the
// library's size.
//
// ponytail: free a mutex once no caller holds it, if keyedMutex gets keys that
// are not bounded, or a library grows large enough to feel it.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[int64]*sync.Mutex
}

func (k *keyedMutex) For(key int64) *sync.Mutex {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.locks == nil {
		k.locks = make(map[int64]*sync.Mutex)
	}

	m, ok := k.locks[key]
	if !ok {
		m = &sync.Mutex{}
		k.locks[key] = m
	}

	return m
}
