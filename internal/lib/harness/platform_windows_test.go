package harness

import (
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// fakeLimit is a short limit that still lets a fake CLI start. Windows can
// take more than 200 ms to start a new copy of the test binary.
const fakeLimit = 2 * time.Second

// The cause of a delivery to an agent with no inbox.
const (
	noClaudeInbox = "has no session file"
	noPiInbox     = "no message pipe"
)

// processRuns reports whether the process pid runs.
func processRuns(pid string) bool {
	id, err := strconv.ParseUint(pid, 10, 32)
	if err != nil {
		return false
	}
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(id))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(process) }()
	event, err := windows.WaitForSingleObject(process, 0)
	return err == nil && event == uint32(windows.WAIT_TIMEOUT)
}

// checkOutputClosed does nothing: Windows has no simple list of the pipes of
// a process.
func checkOutputClosed(*testing.T, string) {}

// processGroup is empty: a Windows process has no group ID to read.
func processGroup() string { return "" }
