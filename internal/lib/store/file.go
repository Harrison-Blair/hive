package store

import (
	"os"
	"time"
)

// conflictWait bounds the retries of retry.
const conflictWait = 2 * time.Second

// ReadFile is os.ReadFile for a file that another process can replace.
func ReadFile(path string) ([]byte, error) {
	var data []byte
	err := retry(func() (err error) {
		data, err = os.ReadFile(path)
		return err
	})
	return data, err
}

// Rename is os.Rename onto a file that another process can have open.
func Rename(from, to string) error {
	return retry(func() error { return os.Rename(from, to) })
}

// Remove is os.Remove for a file that another process can have open.
func Remove(path string) error {
	return retry(func() error { return os.Remove(path) })
}

// retry runs operation again while it fails because another process has the
// file open, at most for conflictWait. Only Windows has such a conflict.
func retry(operation func() error) error {
	deadline := time.Now().Add(conflictWait)
	for {
		err := operation()
		if err == nil || !openConflict(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}
