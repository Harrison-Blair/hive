package stop

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/lib/output"
)

// team saves one record for each name of parents, each in its own pane, with
// the parent that parents gives. It returns the pane ID of each name.
func team(t *testing.T, fake *agenttest.Herdr, home string, parents map[string]string) map[string]string {
	t.Helper()
	fake.AddWorkspace("team", "", false)
	panes := map[string]string{}
	names := make([]string, 0, len(parents))
	for name := range parents {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		pane := fake.AddPane("w1", "")
		panes[name] = pane.ID
		if err := agent.Save(home, agent.Record{Name: name, Pane: pane.ID, Parent: parents[name]}); err != nil {
			t.Fatal(err)
		}
	}
	return panes
}

func stopped(t *testing.T, envelope output.Envelope) []Stopped {
	t.Helper()
	list, ok := envelope.Result.([]Stopped)
	if !ok {
		t.Fatalf("result = %#v, want []Stopped", envelope.Result)
	}
	return list
}

func names(list []Stopped) []string {
	var out []string
	for _, entry := range list {
		out = append(out, entry.Name)
	}
	return out
}

func TestStopDescendantsStopsTheTeamAndKeepsTheParentAndOthers(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	panes := team(t, fake, home, map[string]string{
		"p": "", "c": "p", "c2": "p", "g": "c", "u": "", "uc": "u",
	})
	envelope := stopRun(t, home, Options{Name: "p", Descendants: true})
	if envelope.Outcome != output.OutcomeOK || envelope.Error != nil {
		t.Fatalf("envelope = %+v", envelope)
	}
	// g stops before c, its parent.
	if got, want := names(stopped(t, envelope)), []string{"g", "c", "c2"}; !slices.Equal(got, want) {
		t.Fatalf("stopped = %v, want %v", got, want)
	}
	var closed []string
	for _, request := range fake.Requests("pane.close") {
		closed = append(closed, request.Params["pane_id"].(string))
	}
	if want := []string{panes["g"], panes["c"], panes["c2"]}; !slices.Equal(closed, want) {
		t.Fatalf("pane.close order = %v, want %v", closed, want)
	}
	for _, name := range []string{"c", "c2", "g"} {
		if _, ok := fake.Pane(panes[name]); ok {
			t.Errorf("pane of %s still open", name)
		}
		if _, err := agent.Load(home, name); !errors.Is(err, agent.ErrNotFound) {
			t.Errorf("record of %s: err %v, want not found", name, err)
		}
	}
	for _, name := range []string{"p", "u", "uc"} {
		if _, ok := fake.Pane(panes[name]); !ok {
			t.Errorf("pane of %s closed", name)
		}
		if _, err := agent.Load(home, name); err != nil {
			t.Errorf("record of %s: %v", name, err)
		}
	}
	want := []output.Effect{
		{Resource: "pane", Path: panes["g"], Action: "closed"},
		{Resource: "record", Path: "agents/g.json", Action: "removed"},
		{Resource: "pane", Path: panes["c"], Action: "closed"},
		{Resource: "record", Path: "agents/c.json", Action: "removed"},
		{Resource: "pane", Path: panes["c2"], Action: "closed"},
		{Resource: "record", Path: "agents/c2.json", Action: "removed"},
	}
	if !slices.Equal(envelope.Effects, want) {
		t.Fatalf("effects = %+v, want %+v", envelope.Effects, want)
	}
}

func TestStopDescendantsWithNoDescendantsIsOK(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	team(t, fake, home, map[string]string{"p": ""})
	envelope := stopRun(t, home, Options{Name: "p", Descendants: true})
	if envelope.Outcome != output.OutcomeOK || len(stopped(t, envelope)) != 0 {
		t.Fatalf("envelope = %+v", envelope)
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"effects":[]`) || !strings.Contains(string(data), `"result":[]`) {
		t.Fatalf("json = %s, want empty effects and result lists", data)
	}
}

func TestStopDescendantsUnknownName(t *testing.T) {
	agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	envelope := stopRun(t, home, Options{Name: "ghost", Descendants: true})
	if envelope.Outcome != output.OutcomeFailed || !strings.Contains(errorText(envelope), "unknown agent: ghost") {
		t.Fatalf("envelope = %+v", envelope)
	}
}

func TestStopDescendantsOneFailedCloseIsPartial(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	panes := team(t, fake, home, map[string]string{"p": "", "a": "p", "b": "p"})
	fake.Fail("pane.close", "internal", "boom")
	envelope := stopRun(t, home, Options{Name: "p", Descendants: true})
	if envelope.Outcome != output.OutcomePartial || !strings.Contains(errorText(envelope), "a") || !strings.Contains(errorText(envelope), "boom") {
		t.Fatalf("envelope = %+v", envelope)
	}
	list := stopped(t, envelope)
	if len(list) != 2 || list[0].Name != "a" || list[0].Outcome != output.OutcomeFailed || list[0].Pane != panes["a"] ||
		!strings.Contains(list[0].Error.(string), "boom") ||
		list[1].Name != "b" || list[1].Outcome != output.OutcomeOK || list[1].Error != nil {
		t.Fatalf("result = %+v", list)
	}
	if _, ok := fake.Pane(panes["a"]); !ok {
		t.Fatalf("pane of a closed")
	}
	if _, ok := fake.Pane(panes["b"]); ok {
		t.Fatalf("pane of b still open")
	}
}

func TestStopDescendantsEachFailedCloseIsFailed(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	team(t, fake, home, map[string]string{"p": "", "a": "p", "b": "p"})
	fake.Fail("pane.close", "internal", "boom")
	fake.Fail("pane.close", "internal", "boom")
	envelope := stopRun(t, home, Options{Name: "p", Descendants: true})
	if envelope.Outcome != output.OutcomeFailed || len(stopped(t, envelope)) != 2 {
		t.Fatalf("envelope = %+v", envelope)
	}
}

func TestStopDescendantsResultEntriesHaveTheFields(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	panes := team(t, fake, home, map[string]string{"p": "", "a": "p"})
	data, err := json.Marshal(stopRun(t, home, Options{Name: "p", Descendants: true}))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Result []map[string]any `json:"result"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"name": "a", "pane": panes["a"], "outcome": "ok", "error": nil}
	if len(got.Result) != 1 || len(got.Result[0]) != len(want) {
		t.Fatalf("result = %v, want [%v]", got.Result, want)
	}
	for key, value := range want {
		if got.Result[0][key] != value {
			t.Fatalf("result = %v, want [%v]", got.Result, want)
		}
	}
}

func TestStopDescendantsLogsEachStopWithItsTarget(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	team(t, fake, home, map[string]string{"p": "", "a": "p", "b": "a"})
	log := agenttest.NewLog(t)
	stopRun(t, home, Options{Name: "p", Descendants: true, Logger: log.Logger})
	var targets []string
	for line := range strings.SplitSeq(log.Text(), "\n") {
		var event map[string]any
		if json.Unmarshal([]byte(line), &event) == nil && event["msg"] == "agent stop" {
			targets = append(targets, event["target"].(string))
		}
	}
	if want := []string{"b", "a"}; !slices.Equal(targets, want) {
		t.Fatalf("agent stop targets = %v, want %v", targets, want)
	}
}

// A name that an agent of the team reused can make a cycle of parents. The
// walk ends, and NAME stays.
func TestStopDescendantsKeepsNameInACycle(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	panes := team(t, fake, home, map[string]string{"p": "a", "a": "p"})
	envelope := stopRun(t, home, Options{Name: "p", Descendants: true})
	if got := names(stopped(t, envelope)); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("stopped = %v, want [a]", got)
	}
	if _, ok := fake.Pane(panes["p"]); !ok {
		t.Fatalf("pane of p closed")
	}
}
