package log

import "testing"

// The modes that Go gives for each file and directory that is not read-only.
const (
	fileMode = 0o666
	dirMode  = 0o777
)

func makeFIFO(t *testing.T, _ string) {
	t.Helper()
	t.Skip("Windows has no FIFO in a directory")
}
