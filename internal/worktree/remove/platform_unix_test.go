//go:build !windows

package remove

import (
	"os"
	"path/filepath"
	"testing"
)

// holdDirectory lets git delete the files in the directory at path, but not
// the directory, until release or the end of the test.
func holdDirectory(t *testing.T, path string) (release func()) {
	t.Helper()
	parent := filepath.Dir(path)
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	release = func() { _ = os.Chmod(parent, 0o755) }
	t.Cleanup(release)
	return release
}
