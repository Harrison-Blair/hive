package read

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Harrison-Blair/hive/cmd/common"
	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/spf13/cobra"
)

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "hive", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().Bool("json", false, "")
	root.AddCommand(New())
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func status(err error) int {
	var statusErr *common.StatusError
	if errors.As(err, &statusErr) {
		return statusErr.Status
	}
	return -1
}

// setup makes the agent "kid" with the terminal text output and returns its
// home and pane.
func setup(t *testing.T, output string) (*agenttest.Herdr, string, string) {
	t.Helper()
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	t.Setenv("HIVE_HOME", home)
	t.Setenv("HERDR_PANE_ID", "")
	fake.AddWorkspace("mine", "", false)
	pane := fake.AddPane("w1", "")
	fake.SetOutput(pane.ID, output)
	if err := agent.Save(home, agent.Record{Name: "kid", Pane: pane.ID, Harness: "claude"}); err != nil {
		t.Fatal(err)
	}
	return fake, home, pane.ID
}

func TestReadCLIPrintsThePaneTextAlone(t *testing.T) {
	fake, _, _ := setup(t, "one\nmarker-9\n")
	out, err := execute(t, "read", "kid")
	if status(err) != 0 || out != "one\nmarker-9\n" {
		t.Fatalf("status %d, output %q; want 0 and the pane text alone", status(err), out)
	}
	if got := fake.Requests("pane.read"); len(got) != 1 || got[0].Params["lines"] != float64(80) {
		t.Fatalf("pane.read requests = %v; want one with lines 80", got)
	}
}

func TestReadCLIPassesTheLines(t *testing.T) {
	_, _, _ = setup(t, "1\n2\n3\n4\n5\n6\n7")
	out, err := execute(t, "read", "kid", "--lines", "5")
	if status(err) != 0 || out != "3\n4\n5\n6\n7\n" {
		t.Fatalf("status %d, output %q; want 0 and the last 5 lines", status(err), out)
	}
}

func TestReadCLIRejectsLinesOutOfRange(t *testing.T) {
	for _, lines := range []string{"0", "-1", "1001"} {
		fake, _, _ := setup(t, "x")
		_, err := execute(t, "read", "kid", "--lines", lines)
		var usage *common.UsageError
		if !errors.As(err, &usage) {
			t.Fatalf("--lines %s: error %v; want a usage error", lines, err)
		}
		if got := fake.Requests("pane.read"); len(got) != 0 {
			t.Fatalf("--lines %s: pane.read calls = %d; want none", lines, len(got))
		}
	}
}

func TestReadCLIAcceptsTheLimits(t *testing.T) {
	for _, lines := range []string{"1", "1000"} {
		setup(t, "x")
		if out, err := execute(t, "read", "kid", "--lines", lines); status(err) != 0 {
			t.Fatalf("--lines %s: status %d, output %q", lines, status(err), out)
		}
	}
}

func TestReadCLIJSONResult(t *testing.T) {
	_, _, paneID := setup(t, "a\nb")
	out, err := execute(t, "--json", "read", "kid", "--lines", "1")
	if status(err) != 0 {
		t.Fatalf("status %d, output %q", status(err), out)
	}
	var envelope struct {
		Outcome string
		Result  map[string]any
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("output %q: %v", out, err)
	}
	want := map[string]any{"name": "kid", "pane": paneID, "lines": float64(1), "text": "b", "truncated": true}
	if envelope.Outcome != "ok" || len(envelope.Result) != len(want) {
		t.Fatalf("envelope = %+v; want ok with %v", envelope, want)
	}
	for key, value := range want {
		if envelope.Result[key] != value {
			t.Fatalf("result[%s] = %v; want %v", key, envelope.Result[key], value)
		}
	}
}

func TestReadCLIFailsForAnUnknownAgent(t *testing.T) {
	setup(t, "x")
	out, err := execute(t, "read", "ghost")
	if status(err) != 1 || out != "hive: unknown agent: ghost\n" {
		t.Fatalf("status %d, output %q", status(err), out)
	}
}

func TestReadCLILogsCallerAndTargetOnEachEvent(t *testing.T) {
	_, home, _ := setup(t, "x")
	if out, err := execute(t, "read", "kid"); status(err) != 0 {
		t.Fatalf("status %d, output %q", status(err), out)
	}
	agenttest.CheckAgentFields(t, agenttest.CommandEvents(t, home, "agent read"), "user", "kid",
		"command start", "herdr request", "herdr reply", "agent read", "command end")
}
