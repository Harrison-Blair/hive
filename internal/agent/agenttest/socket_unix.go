//go:build !windows

package agenttest

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// setInboxes makes the directory of the inboxes of the test.
func setInboxes(t testing.TB) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
}

// claudeInbox returns the socket of the Claude Code process in pane. It needs
// no auth line.
func claudeInbox(t testing.TB, pane Pane) (address, auth string) {
	t.Helper()
	return socket(t, "cc-socks", pane.PID), ""
}

func piInbox(t testing.TB, pane Pane) string {
	t.Helper()
	return socket(t, "hive-pi", pane.PID)
}

func socket(t testing.TB, sub string, pid int) string {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), sub)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, strconv.Itoa(pid)+".sock")
}

// processName returns the name that herdr gives the program name.
func processName(name string) string { return name }
