package storetest

import (
	"errors"
	"os"
	"sync"
	"testing"

	"golang.org/x/sys/windows"
)

// Lock takes the lock file at path. The returned function releases it, and
// is safe to call more than one time.
func Lock(t testing.TB, path string) func() {
	t.Helper()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	const flags = windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY
	if err := windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, new(windows.Overlapped)); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	return sync.OnceFunc(func() {
		_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, new(windows.Overlapped))
		_ = file.Close()
	})
}

// Free reports whether no process has the lock file at path open, so no
// process has the lock.
func Free(t testing.TB, path string) bool {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = windows.CloseHandle(handle)
	return true
}
