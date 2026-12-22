package ostest

import "testing"

// SetUserHome makes dir the home directory of the user until the test ends.
// Unix reads it from HOME, and Windows from USERPROFILE.
func SetUserHome(t testing.TB, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}
