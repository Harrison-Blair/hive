package store

import (
	"errors"
	"os"
	"runtime"
	"time"

	"golang.org/x/sys/windows"
)

func unlock(file windows.Handle) {
	// The close releases the lock too, but Windows gives no time limit for
	// that, so a waiter could lose time.
	_ = windows.UnlockFileEx(file, 0, 1, 0, new(windows.Overlapped))
	_ = windows.CloseHandle(file)
}

// acquireLock waits for the lock in the kernel, so the lock goes to a waiter
// when the holder releases it. The handle is overlapped, so hive can cancel
// the wait after wait.
func acquireLock(path string, wait time.Duration) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	file, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return 0, &os.PathError{Op: "open", Path: path, Err: err}
	}
	if err := lockWithin(file, wait); err != nil {
		_ = windows.CloseHandle(file)
		return 0, err
	}
	return file, nil
}

// lockWithin locks the first byte of file, or returns ErrLockTimeout after
// wait. It returns only when no lock request is open.
func lockWithin(file windows.Handle, wait time.Duration) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(event) }()
	// The kernel writes to request until the result is here, so it must not
	// move with the stack.
	request := &windows.Overlapped{HEvent: event}
	var pin runtime.Pinner
	pin.Pin(request)
	defer pin.Unpin()
	err = windows.LockFileEx(file, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, request)
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}
	state, waitErr := windows.WaitForSingleObject(event, uint32(wait.Milliseconds()))
	if state != windows.WAIT_OBJECT_0 {
		_ = windows.CancelIoEx(file, request)
	}
	// The holder can release the lock just before the cancel. The result
	// then is the lock.
	var transferred uint32
	err = windows.GetOverlappedResult(file, request, &transferred, true)
	if errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
		if waitErr != nil {
			return waitErr
		}
		return ErrLockTimeout
	}
	return err
}
