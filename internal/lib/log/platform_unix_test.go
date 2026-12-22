//go:build !windows

package log

import (
	"syscall"
	"testing"
)

// The modes of a new log file and a new log directory.
const (
	fileMode = 0o644
	dirMode  = 0o755
)

func makeFIFO(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
}
