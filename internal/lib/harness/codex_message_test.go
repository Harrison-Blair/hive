package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
)

func init() {
	fakeScenarios["codex-queue"] = func(f *fakeCLI) int {
		// Each call adds its arguments, so a second call shows.
		calls, _ := os.ReadFile(filepath.Join(f.dir, "calls"))
		f.note("calls", string(calls)+strings.Join(os.Args[1:], "\x00")+"\x00")
		fmt.Fprintln(os.Stderr, os.Getenv("HIVE_FAKE_ENV"))
		status, _ := strconv.Atoi(os.Getenv("HIVE_FAKE_STATUS"))
		return status
	}
}

// fakeCodex puts a codex on PATH that prints out and exits with status. It
// returns the directory of its notes.
func fakeCodex(t *testing.T, out string, status int) string {
	t.Helper()
	t.Setenv("HIVE_FAKE_ENV", out)
	t.Setenv("HIVE_FAKE_STATUS", strconv.Itoa(status))
	return installFake(t, "codex", "codex-queue")
}

// codexArgs returns the arguments of each fake codex call, or nil when hive
// did not call it.
func codexArgs(t *testing.T, notes string) []string {
	t.Helper()
	calls := readNote(t, notes, "calls")
	if calls == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(calls, "\x00"), "\x00")
}

func codexPane(t *testing.T, session string) (*agenttest.Herdr, string) {
	t.Helper()
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("w", "", false)
	fake.StartAgent(pane.ID, "kid", "codex", "idle")
	fake.SetSession(pane.ID, session)
	return fake, pane.ID
}

func TestCodexDeliverQueuesTheMessageOnTheThread(t *testing.T) {
	notes := fakeCodex(t, "Queued message", 0)
	fake, paneID := codexPane(t, "01a18ed7-6603-7fc1-9d78-2a5e693e23fb")
	profile, _ := Lookup("codex")
	if err := profile.Deliver(deliverCtx(t), paneID, "boss", "⬢ boss: say \"hi\"\nnow", nil); err != nil {
		t.Fatalf("Deliver error = %v", err)
	}
	want := []string{"queue", "--thread", "01a18ed7-6603-7fc1-9d78-2a5e693e23fb", "--message", "⬢ boss: say \"hi\"\nnow"}
	if got := codexArgs(t, notes); !slices.Equal(got, want) {
		t.Fatalf("codex args = %q; want %q", got, want)
	}
	for _, method := range []string{"agent.prompt", "pane.send_input"} {
		if got := fake.Requests(method); len(got) != 0 {
			t.Fatalf("%s calls = %d; want none", method, len(got))
		}
	}
}

func TestCodexDeliverFailsWithoutSession(t *testing.T) {
	notes := fakeCodex(t, "Queued message", 0)
	_, paneID := codexPane(t, "")
	profile, _ := Lookup("codex")
	err := profile.Deliver(deliverCtx(t), paneID, "boss", "hi", nil)
	if err == nil || !strings.Contains(err.Error(), "no session ID") || !strings.Contains(err.Error(), "first turn") {
		t.Fatalf("Deliver error = %v; want no session ID and the fix", err)
	}
	if got := codexArgs(t, notes); got != nil {
		t.Fatalf("codex args = %q; want no call", got)
	}
}

func TestCodexDeliverReportsAFailedQueue(t *testing.T) {
	fakeCodex(t, "no rollout found for thread id", 1)
	_, paneID := codexPane(t, "01a18ed7-6603-7fc1-9d78-2a5e693e23fb")
	profile, _ := Lookup("codex")
	err := profile.Deliver(deliverCtx(t), paneID, "boss", "hi", nil)
	if err == nil || !strings.Contains(err.Error(), "no rollout found") {
		t.Fatalf("Deliver error = %v; want the codex error", err)
	}
}

func TestCodexDeliverFailsWhenCodexQueueHangs(t *testing.T) {
	// The child of the fake keeps the output pipe open after codex is killed.
	notes := installFake(t, "codex", "update-hangs")
	defer killNote(t, notes, "child")
	defer func(previous time.Duration) { queueTimeout = previous }(queueTimeout)
	// The fake needs time to start its child before the limit.
	queueTimeout = 1500 * time.Millisecond
	_, paneID := codexPane(t, "01a18ed7-6603-7fc1-9d78-2a5e693e23fb")
	profile, _ := Lookup("codex")
	started := time.Now()
	err := profile.Deliver(deliverCtx(t), paneID, "boss", "hi", nil)
	if err == nil || !strings.Contains(err.Error(), "did not finish within") {
		t.Fatalf("Deliver error = %v; want a timeout", err)
	}
	if elapsed := time.Since(started); elapsed > 6*time.Second {
		t.Fatalf("Deliver took %s; want it bounded", elapsed)
	}
}
