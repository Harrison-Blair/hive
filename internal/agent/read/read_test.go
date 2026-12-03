package read

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/lib/output"
)

func readRun(t *testing.T, home string, options Options) output.Envelope {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return Run(ctx, home, options)
}

// setup makes the agent "kid" in a fake pane with the terminal text output.
func setup(t *testing.T, output string) (*agenttest.Herdr, string, string) {
	t.Helper()
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	fake.AddWorkspace("mine", "", false)
	pane := fake.AddPane("w1", "")
	fake.SetOutput(pane.ID, output)
	if err := agent.Save(home, agent.Record{Name: "kid", Pane: pane.ID, Harness: "claude"}); err != nil {
		t.Fatal(err)
	}
	return fake, home, pane.ID
}

func TestReadGivesTheRecentUnwrappedTextOfThePane(t *testing.T) {
	fake, home, paneID := setup(t, "one\ntwo\nmarker-7")
	envelope := readRun(t, home, Options{Name: "kid", Lines: 80})
	if envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	want := Result{Name: "kid", Pane: paneID, Lines: 80, Text: "one\ntwo\nmarker-7", Truncated: false}
	if got := envelope.Result.(Result); got != want {
		t.Fatalf("result = %+v; want %+v", got, want)
	}
	requests := fake.Requests("pane.read")
	if len(requests) != 1 {
		t.Fatalf("pane.read calls = %d; want 1", len(requests))
	}
	params := requests[0].Params
	if params["pane_id"] != paneID || params["source"] != "recent_unwrapped" || params["format"] != "text" || params["lines"] != float64(80) {
		t.Fatalf("params = %v", params)
	}
}

func TestReadPassesTheLineLimit(t *testing.T) {
	_, home, _ := setup(t, "1\n2\n3\n4\n5\n6\n7")
	envelope := readRun(t, home, Options{Name: "kid", Lines: 5})
	got := envelope.Result.(Result)
	if got.Text != "3\n4\n5\n6\n7" || !got.Truncated || got.Lines != 5 {
		t.Fatalf("result = %+v; want the last 5 lines, truncated", got)
	}
}

func TestReadFailsForAnUnknownAgent(t *testing.T) {
	fake, home, _ := setup(t, "")
	envelope := readRun(t, home, Options{Name: "ghost", Lines: 80})
	if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "agent" || envelope.Error != "unknown agent: ghost" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := fake.Requests("pane.read"); len(got) != 0 {
		t.Fatalf("pane.read calls = %d; want none", len(got))
	}
}

func TestReadFailsForAGonePane(t *testing.T) {
	fake, home, paneID := setup(t, "")
	fake.ClosePane(paneID)
	envelope := readRun(t, home, Options{Name: "kid", Lines: 80})
	want := "agent kid is gone: herdr has no pane " + paneID
	if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "agent" || envelope.Error != want {
		t.Fatalf("envelope = %+v; want failed in phase agent with %q", envelope, want)
	}
}

func TestReadLogsNoPaneText(t *testing.T) {
	_, home, _ := setup(t, "token=s3cr3t")
	log := agenttest.NewLog(t)
	envelope := readRun(t, home, Options{Name: "kid", Lines: 80, Logger: log.Logger})
	if envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	if strings.Contains(log.Text(), "s3cr3t") {
		t.Fatalf("log = %s; want no pane text", log.Text())
	}
	if event := log.Event("agent read"); event["outcome"] != "ok" || event["target"] != "kid" {
		t.Fatalf("agent read event = %v", event)
	}
}

// The text output ends with one newline, so the shell prompt starts on its
// own line. A pane text that ends with a newline gets no second one.
func TestTextEndsWithOneNewline(t *testing.T) {
	for text, want := range map[string]string{"a\nmarker": "a\nmarker\n", "a\nmarker\n": "a\nmarker\n"} {
		envelope := output.Envelope{Outcome: output.OutcomeOK, Result: Result{Name: "kid", Pane: "w1:p2", Lines: 80, Text: text}}
		if got := Text(envelope); got != want {
			t.Fatalf("Text of %q = %q; want %q", text, got, want)
		}
	}
	if got := Text(output.Failed("agent", "unknown agent: x")); got != "" {
		t.Fatalf("Text of a failure = %q; want empty", got)
	}
}
