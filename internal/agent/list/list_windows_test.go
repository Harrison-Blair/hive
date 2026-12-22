package list

import (
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
)

// herdr on Windows can give a node process with no arguments, which can be a
// live harness.
func TestListKeepsAnOldRecordWithUnclearProcessData(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	_, pane := fake.AddWorkspace("mine", "", false)
	fake.SetProcess(pane.ID, "node.exe")
	pane.NoArgv = true
	save(t, home, agent.Record{Name: "kid", Pane: pane.ID, Harness: "codex", StartedAt: now.Add(-time.Hour)})

	if envelope := listAt(t, home, nil); len(envelope.Effects) != 0 || !recordExists(t, home, "kid") {
		t.Fatalf("envelope = %+v; want the record kept", envelope)
	}
}
