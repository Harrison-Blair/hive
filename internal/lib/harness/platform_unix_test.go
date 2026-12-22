//go:build !windows

package harness

import (
	"bytes"
	"os"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// fakeLimit is a short limit that still lets a fake CLI start.
const fakeLimit = 200 * time.Millisecond

// The cause of a delivery to an agent with no inbox.
const (
	noClaudeInbox = "no message socket"
	noPiInbox     = "no message socket"
)

// processRuns reports whether the process pid runs. A zombie does not: it
// runs no code and holds no pipe.
func processRuns(pid string) bool {
	stat, err := os.ReadFile("/proc/" + pid + "/stat")
	if os.IsNotExist(err) {
		return false
	}
	if err == nil {
		// The state follows the ") " that ends the command name.
		if i := bytes.LastIndex(stat, []byte(") ")); i >= 0 && len(stat) > i+2 && stat[i+2] == 'Z' {
			return false
		}
	}
	return true
}

// checkOutputClosed fails the test when this process still holds the output
// pipe of the process pid.
func checkOutputClosed(t *testing.T, pid string) {
	t.Helper()
	pipe, err := os.Readlink("/proc/" + pid + "/fd/1")
	if err != nil {
		t.Fatalf("output of the child: %v", err)
	}
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if target, err := os.Readlink("/proc/self/fd/" + entry.Name()); err == nil && target == pipe {
			t.Fatalf("hive still holds the output %s of the CLI as file %s", pipe, entry.Name())
		}
	}
}

// processGroup returns the process group of this process.
func processGroup() string { return strconv.Itoa(syscall.Getpgrp()) }
