package harness

import (
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/lib/ostest"
)

func TestRunningKnowsAWindowsProcess(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("w", "", false)
	fake.SetProcess(pane.ID, "Claude.EXE")
	for kind, want := range map[string]bool{"claude": true, "codex": false} {
		profile, _ := Lookup(kind)
		if running, err := Running(deliverCtx(t), profile, pane.ID, nil); err != nil || running != want {
			t.Errorf("Running(%s) = %v, %v; want %v", kind, running, err, want)
		}
	}
}

// A node or a cmd with no arguments can be an agent, so Running must not say
// that the agent ended.
func TestRunningFailsForUnclearProcessData(t *testing.T) {
	for _, process := range []string{"node.exe", "cmd.exe"} {
		fake := agenttest.NewHerdr(t)
		_, pane := fake.AddWorkspace("w", "", false)
		fake.SetProcess(pane.ID, process)
		pane.NoArgv = true
		profile, _ := Lookup("codex")
		if running, err := Running(deliverCtx(t), profile, pane.ID, nil); err == nil {
			t.Errorf("%s: Running = %v, nil; want an error", process, running)
		}
	}
}

func init() {
	// start-codex runs codex and waits for it, as bare hive does.
	fakeScenarios["start-codex"] = func(f *fakeCLI) int {
		codex := exec.Command("codex")
		codex.Env = append(os.Environ(), "HIVE_FAKE_CLI=sleep", "HIVE_FAKE_DIR=")
		if err := codex.Start(); err != nil {
			panic(err)
		}
		f.note("child", strconv.Itoa(codex.Process.Pid))
		_ = codex.Wait()
		return 0
	}
}

// startFake installs a program name that runs scenario, and starts it as a
// child of the test. It returns the directory of its notes and its process ID.
func startFake(t *testing.T, name, scenario string, others ...string) (string, int) {
	t.Helper()
	notes := installFake(t, name, scenario)
	for _, other := range others {
		if err := ostest.Self(os.Getenv("PATH"), other); err != nil {
			t.Fatal(err)
		}
	}
	program := exec.Command(name)
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = program.Process.Kill(); _ = program.Wait() })
	return notes, program.Process.Pid
}

// herdr gives only the shell when the shell runs two agents. The test is the
// shell here, and a live codex runs below a bare hive.
func TestRunningFailsWhenTheShellStillHasTheHarness(t *testing.T) {
	notes, _ := startFake(t, "hive", "start-codex", "codex")
	t.Cleanup(func() { killNote(t, notes, "child") })
	for deadline := time.Now().Add(20 * time.Second); readNote(t, notes, "child") == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the fake hive started no codex")
		}
	}
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("w", "", false)
	fake.SetProcess(pane.ID, "powershell.exe")
	pane.PID, pane.ShellPID = os.Getpid(), os.Getpid()
	profile, _ := Lookup("codex")
	if running, err := Running(deliverCtx(t), profile, pane.ID, nil); err == nil {
		t.Errorf("Running(codex) = %v, nil; want an error", running)
	}
	profile, _ = Lookup("claude")
	if running, err := Running(deliverCtx(t), profile, pane.ID, nil); err != nil || running {
		t.Errorf("Running(claude) = %v, %v; want false", running, err)
	}
}

// A pi from npm that runs after another agent ended is clear data: it does not
// keep the record of the old agent.
func TestRunningKnowsThatAnotherAgentTookThePane(t *testing.T) {
	_, pid := startFake(t, "node", "sleep")
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("w", "", false)
	fake.SetProcess(pane.ID, "node.exe")
	fake.SetArgs(pane.ID, []string{`C:\npm\node_modules\@earendil-works\pi-coding-agent\dist\cli.js`})
	pane.PID, pane.ShellPID = pid, os.Getpid()
	for kind, want := range map[string]bool{"claude": false, "codex": false, "pi": true} {
		profile, _ := Lookup(kind)
		if running, err := Running(deliverCtx(t), profile, pane.ID, nil); err != nil || running != want {
			t.Errorf("Running(%s) = %v, %v; want %v", kind, running, err, want)
		}
	}
}
