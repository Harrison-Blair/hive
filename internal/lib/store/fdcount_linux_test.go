package store

import (
	"os"
	"testing"
)

// openFDCount counts the open descriptors of the test process.
func openFDCount(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}
