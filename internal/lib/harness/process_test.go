package harness

import (
	"testing"

	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
)

// The names and the arguments that herdr 0.9.5 gives for a Windows pane.
func TestRunningKnowsTheWindowsProcesses(t *testing.T) {
	const npm = `C:\Users\u\AppData\Roaming\npm\node_modules\`
	cases := []struct {
		name, process string
		args          []string
		kind          string
	}{
		{"native claude", "claude.exe", []string{"--model", "opus"}, "claude"},
		{"upper case", "Claude.EXE", nil, "claude"},
		{"native codex", "codex.exe", nil, "codex"},
		{"native pi", "pi.exe", nil, "pi"},
		{"codex from npm", "node.exe", []string{npm + `@openai\codex\bin\codex.js`, "--model", "m"}, "codex"},
		{"pi from npm", "node.exe", []string{npm + `@earendil-works\pi-coding-agent\dist\cli.js`}, "pi"},
		{"pi bundle", "node.exe", []string{"--no-warnings", npm + `@earendil-works\pi-coding-agent\dist\bundle\cli.js`}, "pi"},
		{"pi installer", "node.exe", []string{`C:\Users\u\.pi\bin\pi-launcher.js`}, "pi"},
		{"codex.cmd", "cmd.exe", []string{"/D", "/S", "/C", `C:\Users\u\AppData\Roaming\npm\codex.cmd --model gpt-5`}, "codex"},
		{"quoted codex.cmd", "cmd.exe", []string{"/d", "/s", "/c", `""C:\Program Files\npm\codex.cmd" "--model" "m""`}, "codex"},
		{"other node program", "node.exe", []string{`C:\src\server.js`, npm + `@openai\codex\bin\codex.js`}, ""},
		{"codex.cmd below a path with a space", "cmd.exe", []string{"/c", `C:\Program`, `Files\npm\codex.cmd --model m`}, "codex"},
		{"other cmd command", "cmd.exe", []string{"/c", `C:\src\build.cmd codex`}, ""},
		{"cmd shell", "cmd.exe", []string{"/k"}, ""},
		{"PowerShell", "pwsh.exe", nil, ""},
		{"longer name", "claude-helper.exe", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := agenttest.NewHerdr(t)
			_, pane := fake.AddWorkspace("w", "", false)
			fake.SetProcess(pane.ID, tc.process)
			fake.SetArgs(pane.ID, tc.args)
			for _, kind := range []string{"claude", "codex", "pi"} {
				profile, _ := Lookup(kind)
				if got, err := Running(deliverCtx(t), profile, pane.ID, nil); err != nil || got != (kind == tc.kind) {
					t.Errorf("Running(%s) = %v, %v; want %v", kind, got, err, kind == tc.kind)
				}
			}
		})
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
