package spawn

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
)

// placements are the places of a spawn. Each setup opens workspaces and sets
// the placement options.
var placements = []struct {
	name  string
	setup func(t *testing.T, fake *agenttest.Herdr, home string, options *Options)
}{
	{"new tab in the caller workspace", func(t *testing.T, fake *agenttest.Herdr, home string, options *Options) {
		_, pane := fake.AddWorkspace("mine", "", false)
		options.CallerPane = pane.ID
	}},
	{"new tab in the open workspace of a checkout", func(t *testing.T, fake *agenttest.Herdr, home string, options *Options) {
		repo := agenttest.GitRepo(t)
		fake.AddWorkspace("any", repo, false)
		options.Cwd, options.Branch = repo, "main"
	}},
	{"agent tab of the new checkout of a branch", func(t *testing.T, fake *agenttest.Herdr, home string, options *Options) {
		options.Cwd, options.Branch = agenttest.GitRepo(t), "feat-x"
	}},
	{"root pane of a new workspace of a directory", func(t *testing.T, fake *agenttest.Herdr, home string, options *Options) {
		options.Directory = t.TempDir()
	}},
	{"new tab in the open workspace of a directory", func(t *testing.T, fake *agenttest.Herdr, home string, options *Options) {
		dir := t.TempDir()
		fake.AddWorkspace("builder", dir, false)
		options.Directory = dir
	}},
	{"new tab in the caller workspace for a directory", func(t *testing.T, fake *agenttest.Herdr, home string, options *Options) {
		_, pane := fake.AddWorkspace("mine", "", false)
		options.CallerPane, options.Directory = pane.ID, t.TempDir()
	}},
}

// spawnIn spawns the agent kid with harness in the placement test and returns
// its pane.
func spawnIn(t *testing.T, test int, harness string) (agenttest.Pane, string) {
	t.Helper()
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	options := base("kid")
	options.Harness = harness
	placements[test].setup(t, fake, home, &options)
	if envelope := spawnRun(t, home, options); envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	record, err := agent.Load(home, "kid")
	if err != nil {
		t.Fatal(err)
	}
	pane, _ := fake.Pane(record.Pane)
	return pane, home
}

// TestSpawnGivesTheAgentTheHome checks that each placement starts the harness
// with HIVE_HOME set to the home of the caller, so the hive commands of the
// agent use the same home.
func TestSpawnGivesTheAgentTheHome(t *testing.T) {
	for i, test := range placements {
		t.Run(test.name, func(t *testing.T) {
			pane, home := spawnIn(t, i, "pi")
			if got := pane.StartEnv["HIVE_HOME"]; got != home {
				t.Fatalf("HIVE_HOME of the agent = %q; want the home %q (start env %v)", got, home, pane.StartEnv)
			}
		})
	}
}

// TestSpawnGivesClaudeTheTrustEnv checks that each placement, the root pane
// of a new workspace too, starts Claude Code with
// CLAUDE_CODE_SANDBOXED=1, so Claude shows no trust dialog.
func TestSpawnGivesClaudeTheTrustEnv(t *testing.T) {
	for i, test := range placements {
		t.Run(test.name, func(t *testing.T) {
			pane, home := spawnIn(t, i, "claude")
			if got := pane.StartEnv["CLAUDE_CODE_SANDBOXED"]; got != "1" {
				t.Fatalf("CLAUDE_CODE_SANDBOXED of the agent = %q; want 1 (start env %v)", got, pane.StartEnv)
			}
			if got := pane.StartEnv["HIVE_HOME"]; got != home {
				t.Fatalf("HIVE_HOME of the agent = %q; want the home %q (start env %v)", got, home, pane.StartEnv)
			}
		})
	}
}

// TestSpawnLetsClaudeAcceptMessages checks that each placement starts Claude
// Code with the setting that accepts the messages of hive agent send.
func TestSpawnLetsClaudeAcceptMessages(t *testing.T) {
	for i, test := range placements {
		t.Run(test.name, func(t *testing.T) {
			pane, _ := spawnIn(t, i, "claude")
			index := slices.Index(pane.Args, "--settings")
			if index < 0 || index+1 >= len(pane.Args) || pane.Args[index+1] != `{"crossSessionInbound":"accept"}` {
				t.Fatalf("args of the agent = %q; want --settings with crossSessionInbound accept", pane.Args)
			}
		})
	}
}

// TestSpawnGivesPiTheInboxExtension checks that each placement writes the
// hive-inbox extension below the home and starts Pi with it.
func TestSpawnGivesPiTheInboxExtension(t *testing.T) {
	for i, test := range placements {
		t.Run(test.name, func(t *testing.T) {
			pane, home := spawnIn(t, i, "pi")
			path := filepath.Join(home, "extensions", "hive-inbox.ts")
			index := slices.Index(pane.Args, "-e")
			if index < 0 || index+1 >= len(pane.Args) || pane.Args[index+1] != path {
				t.Fatalf("args of the agent = %q; want -e %s", pane.Args, path)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("extension: %v", err)
			}
		})
	}
}

// TestSpawnGivesPiTheTrustArgs checks that each placement starts Pi with
// --approve.
func TestSpawnGivesPiTheTrustArgs(t *testing.T) {
	for i, test := range placements {
		t.Run(test.name, func(t *testing.T) {
			pane, _ := spawnIn(t, i, "pi")
			if !slices.Contains(pane.Args, "--approve") {
				t.Fatalf("args of the agent = %q; want --approve", pane.Args)
			}
		})
	}
}

func TestSpawnSkipsCodexUpdateCheck(t *testing.T) {
	want := []string{"--no-daemon", "--dangerously-bypass-approvals-and-sandbox", "--model", "prov/m1", "-c", "check_for_update_on_startup=false"}
	for i, test := range placements {
		t.Run(test.name, func(t *testing.T) {
			pane, _ := spawnIn(t, i, "codex")
			if !slices.Equal(pane.Args, want) {
				t.Fatalf("agent.start args = %q; want %q", pane.Args, want)
			}
		})
	}
}
