//go:build !windows

package ostest

import (
	"os"
	"path/filepath"
	"testing"
)

// Script writes the shell script text to dir as the program name.
func Script(dir, name, text string) error {
	return os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755)
}

// Forward puts the program name in dir, which runs the program at path.
func Forward(dir, name, path string) error {
	return os.Symlink(path, filepath.Join(dir, name))
}

// Self puts the running test binary in dir as the program name.
func Self(dir, name string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return Script(dir, name, "#!/bin/sh\nexec '"+self+"' \"$@\"\n")
}

// DenyRead makes the file at path unreadable until the test ends.
func DenyRead(t testing.TB, path string) {
	t.Helper()
	deny(t, path, 0, 0o600)
}

// DenyWrite makes the directory at path refuse a new file until the test
// ends.
func DenyWrite(t testing.TB, path string) {
	t.Helper()
	deny(t, path, 0o555, 0o755)
}

func deny(t testing.TB, path string, mode, restored os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, restored) })
}
