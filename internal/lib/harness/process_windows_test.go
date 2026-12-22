package harness

import (
	"os"
	"os/exec"
	"testing"

	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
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

// herdr gives only the shell when the shell started two agents. The test is
// the shell here, and its child is a live codex.
func TestRunningFailsWhenTheShellStillHasTheHarness(t *testing.T) {
	installFake(t, "codex", "sleep")
	codex := exec.Command("codex")
	if err := codex.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = codex.Process.Kill(); _ = codex.Wait() })
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("w", "", false)
	fake.SetProcess(pane.ID, "powershell.exe")
	pane.PID = os.Getpid() + 1 // the fake gives PID - 1 as the shell
	profile, _ := Lookup("codex")
	if running, err := Running(deliverCtx(t), profile, pane.ID, nil); err == nil {
		t.Errorf("Running(codex) = %v, nil; want an error", running)
	}
	profile, _ = Lookup("claude")
	if running, err := Running(deliverCtx(t), profile, pane.ID, nil); err != nil || running {
		t.Errorf("Running(claude) = %v, %v; want false", running, err)
	}
}
