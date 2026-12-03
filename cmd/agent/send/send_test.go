package send

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/cmd/common"
	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/lib/harness"
	"github.com/spf13/cobra"
)

func execute(t *testing.T, args ...string) (int, string) {
	t.Helper()
	root := &cobra.Command{Use: "hive", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().Bool("json", false, "")
	root.AddCommand(New())
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	var status *common.StatusError
	if errors.As(err, &status) {
		return status.Status, out.String()
	}
	if err != nil {
		return -1, err.Error()
	}
	return 0, out.String()
}

// claudeAgent starts a fake claude agent in pane with an inbox socket.
func claudeAgent(t *testing.T, fake *agenttest.Herdr, paneID string) <-chan string {
	t.Helper()
	profile, err := harness.Lookup("claude")
	if err != nil {
		t.Fatal(err)
	}
	fake.StartAgent(paneID, "kid", "claude", "idle")
	fake.SetArgs(paneID, profile.Args("m", nil))
	pane, _ := fake.Pane(paneID)
	return agenttest.ListenClaude(t, pane.PID)
}

func TestSendCLISendsTextFromCallerPane(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	t.Setenv("HIVE_HOME", home)
	_, boss := fake.AddWorkspace("mine", "", false)
	kid := fake.AddPane("w1", "")
	lines := claudeAgent(t, fake, kid.ID)
	for _, record := range []agent.Record{{Name: "boss", Pane: boss.ID}, {Name: "kid", Pane: kid.ID, Harness: "claude"}} {
		if err := agent.Save(home, record); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HERDR_PANE_ID", boss.ID)
	if status, out := execute(t, "send", "kid", "hi there"); status != 0 {
		t.Fatalf("status %d, output %q", status, out)
	}
	want := `{"type":"user","message":{"role":"user","content":"<cross-session-message from-name=\"boss\">\n⬢ boss: hi there\n</cross-session-message>"}}` + "\n"
	select {
	case line := <-lines:
		if line != want {
			t.Fatalf("line = %q; want %q", line, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no message reached the socket")
	}
}

func TestSendCLINeedsNameAndText(t *testing.T) {
	if status, _ := execute(t, "send", "kid"); status == 0 {
		t.Fatalf("status 0 for a send without TEXT")
	}
}

func TestSendCLILogsCallerAndTargetOnEachEvent(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	t.Setenv("HIVE_HOME", home)
	_, boss := fake.AddWorkspace("mine", "", false)
	kid := fake.AddPane("w1", "")
	claudeAgent(t, fake, kid.ID)
	for _, record := range []agent.Record{{Name: "boss", Pane: boss.ID}, {Name: "kid", Pane: kid.ID, Harness: "claude"}} {
		if err := agent.Save(home, record); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HERDR_PANE_ID", boss.ID)
	if status, out := execute(t, "send", "kid", "hi"); status != 0 {
		t.Fatalf("status %d, output %q", status, out)
	}
	agenttest.CheckAgentFields(t, agenttest.CommandEvents(t, home, "agent send"), "boss", "kid",
		"command start", "herdr request", "herdr reply", "agent send", "command end")
}

func TestSendCLILogsUserWhenThePaneHasNoRecord(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	t.Setenv("HIVE_HOME", home)
	fake.AddWorkspace("mine", "", false)
	kid := fake.AddPane("w1", "")
	claudeAgent(t, fake, kid.ID)
	if err := agent.Save(home, agent.Record{Name: "kid", Pane: kid.ID, Harness: "claude"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_PANE_ID", "")
	if status, out := execute(t, "send", "kid", "hi"); status != 0 {
		t.Fatalf("status %d, output %q", status, out)
	}
	agenttest.CheckAgentFields(t, agenttest.CommandEvents(t, home, "agent send"), "user", "kid", "command start", "command end")
}

// A caller with no record gets the sender unregistered in the JSON result
// and in the delivered text.
func TestSendCLIJSONNamesAnUnregisteredSender(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	t.Setenv("HIVE_HOME", home)
	fake.AddWorkspace("mine", "", false)
	kid := fake.AddPane("w1", "")
	lines := claudeAgent(t, fake, kid.ID)
	if err := agent.Save(home, agent.Record{Name: "kid", Pane: kid.ID, Harness: "claude"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_PANE_ID", "")
	status, out := execute(t, "--json", "send", "kid", "hi")
	if status != 0 {
		t.Fatalf("status %d, output %q", status, out)
	}
	var envelope struct {
		Outcome string
		Result  struct{ Name, Sender string }
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("output is not JSON: %v; output %q", err, out)
	}
	if envelope.Outcome != "ok" || envelope.Result.Name != "kid" || envelope.Result.Sender != "unregistered" {
		t.Fatalf("envelope = %+v; want ok with the sender unregistered", envelope)
	}
	want := `{"type":"user","message":{"role":"user","content":"<cross-session-message from-name=\"unregistered\">\n⬢ unregistered: hi\n</cross-session-message>"}}` + "\n"
	select {
	case line := <-lines:
		if line != want {
			t.Fatalf("line = %q; want %q", line, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no message reached the socket")
	}
}

func TestSendCLILogsTheTargetOnAFailedCallerLookup(t *testing.T) {
	agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	t.Setenv("HIVE_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agents", "broken.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	execute(t, "send", "kid", "hi")
	agenttest.CheckAgentFields(t, agenttest.CommandEvents(t, home, "agent send"), "user", "kid", "caller lookup failed", "command start", "command end")
}

// TestSendCLILogsTheLevelOfTheOutcome checks the level of the agent send
// event in the log file: WARN for partial and ERROR for failed.
func TestSendCLILogsTheLevelOfTheOutcome(t *testing.T) {
	cases := []struct {
		name, outcome, level string
		args                 []string
	}{
		{"partial", "partial", "WARN", []string{"send", "--wait", "kid", "hi"}},
		{"failed", "failed", "ERROR", []string{"send", "ghost", "hi"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := agenttest.NewHerdr(t)
			home := agenttest.Home(t)
			t.Setenv("HIVE_HOME", home)
			t.Setenv("HERDR_PANE_ID", "")
			fake.AddWorkspace("mine", "", false)
			kid := fake.AddPane("w1", "")
			claudeAgent(t, fake, kid.ID)
			fake.NoTurn = true
			if err := agent.Save(home, agent.Record{Name: "kid", Pane: kid.ID, Harness: "claude"}); err != nil {
				t.Fatal(err)
			}
			execute(t, test.args...)
			for _, event := range agenttest.CommandEvents(t, home, "agent send") {
				if event["msg"] == "agent send" {
					if event["outcome"] != test.outcome || event["level"] != test.level {
						t.Fatalf("agent send event = %v; want outcome %s at level %s", event, test.outcome, test.level)
					}
					return
				}
			}
			t.Fatal("no agent send event")
		})
	}
}

// usageError runs args and returns the usage error message, or fails.
func usageError(t *testing.T, args ...string) string {
	t.Helper()
	root := &cobra.Command{Use: "hive", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().Bool("json", false, "")
	root.AddCommand(New())
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(args)
	var usage *common.UsageError
	if err := root.Execute(); !errors.As(err, &usage) {
		t.Fatalf("error = %v; want a usage error", err)
	}
	return usage.Message
}

func TestSendCLIRejectsABadNameList(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"empty last name", []string{"send", "kid,", "hi"}, "NAME list has an empty name"},
		{"empty first name", []string{"send", ",kid", "hi"}, "NAME list has an empty name"},
		{"empty middle name", []string{"send", "kid,,sis", "hi"}, "NAME list has an empty name"},
		{"repeated name", []string{"send", "kid,sis,kid", "hi"}, "NAME list repeats kid"},
		{"wait with a list", []string{"send", "--wait", "kid,sis", "hi"}, "--wait takes one NAME"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := agenttest.NewHerdr(t)
			home := agenttest.Home(t)
			t.Setenv("HIVE_HOME", home)
			t.Setenv("HERDR_PANE_ID", "")
			fake.AddWorkspace("mine", "", false)
			kid := fake.AddPane("w1", "")
			lines := claudeAgent(t, fake, kid.ID)
			if err := agent.Save(home, agent.Record{Name: "kid", Pane: kid.ID, Harness: "claude"}); err != nil {
				t.Fatal(err)
			}
			if got := usageError(t, test.args...); got != test.want {
				t.Fatalf("usage error = %q; want %q", got, test.want)
			}
			select {
			case line := <-lines:
				t.Fatalf("line = %q; want no delivery", line)
			case <-time.After(200 * time.Millisecond):
			}
		})
	}
}

// twoAgents saves the claude agents kid and sis and the caller boss. It
// returns the home and the lines that reach the socket of kid.
func twoAgents(t *testing.T) (string, <-chan string) {
	t.Helper()
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	t.Setenv("HIVE_HOME", home)
	_, boss := fake.AddWorkspace("mine", "", false)
	kid := fake.AddPane("w1", "")
	sis := fake.AddPane("w1", "")
	kidLines := claudeAgent(t, fake, kid.ID)
	profile, err := harness.Lookup("claude")
	if err != nil {
		t.Fatal(err)
	}
	fake.StartAgent(sis.ID, "sis", "claude", "idle")
	fake.SetArgs(sis.ID, profile.Args("m", nil))
	listenBeside(t, sis.PID)
	for _, record := range []agent.Record{{Name: "boss", Pane: boss.ID}, {Name: "kid", Pane: kid.ID, Harness: "claude"}, {Name: "sis", Pane: sis.ID, Harness: "claude"}} {
		if err := agent.Save(home, record); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HERDR_PANE_ID", boss.ID)
	return home, kidLines
}

func TestSendCLIJSONOfAListHasOneEntryPerName(t *testing.T) {
	_, _ = twoAgents(t)
	status, out := execute(t, "--json", "send", "sis,kid", "hi")
	if status != 0 {
		t.Fatalf("status %d, output %q", status, out)
	}
	var envelope struct {
		Outcome string
		Result  []map[string]any
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("output is not JSON: %v; output %q", err, out)
	}
	if envelope.Outcome != "ok" || len(envelope.Result) != 2 {
		t.Fatalf("envelope = %+v", envelope)
	}
	for i, name := range []string{"sis", "kid"} {
		entry := envelope.Result[i]
		keys := make([]string, 0, len(entry))
		for key := range entry {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, []string{"error", "name", "outcome", "pane", "sender", "status"}) {
			t.Fatalf("entry %d keys = %q", i, keys)
		}
		if entry["name"] != name || entry["sender"] != "boss" || entry["outcome"] != "ok" || entry["error"] != nil {
			t.Fatalf("entry %d = %v; want %s ok from boss", i, entry, name)
		}
	}
}

// Each delivery of a list logs agent messaged with the target of that
// delivery.
func TestSendCLILogsEachDeliveryOfAList(t *testing.T) {
	home, _ := twoAgents(t)
	if status, out := execute(t, "send", "kid,sis", "hi"); status != 0 {
		t.Fatalf("status %d, output %q", status, out)
	}
	var messaged []any
	requests := map[any]int{}
	for _, event := range agenttest.CommandEvents(t, home, "agent send") {
		switch event["msg"] {
		case "agent messaged":
			messaged = append(messaged, event["target"])
		case "herdr request":
			requests[event["target"]]++
		case "command start", "command end":
			if event["target"] != nil {
				t.Fatalf("event %v has target %v; want none for a list", event["msg"], event["target"])
			}
		}
	}
	if !slices.Equal(messaged, []any{"kid", "sis"}) {
		t.Fatalf("agent messaged targets = %v; want kid, sis", messaged)
	}
	if len(requests) != 2 || requests["kid"] == 0 || requests["sis"] == 0 {
		t.Fatalf("herdr request targets = %v; want only kid and sis", requests)
	}
}

// A list with an unknown name fails as one unknown name fails, and sends
// nothing.
func TestSendCLIListWithAnUnknownNameFails(t *testing.T) {
	_, kidLines := twoAgents(t)
	status, out := execute(t, "send", "kid,nope", "hi")
	if status != 1 || !strings.Contains(out, "hive: unknown agent: nope") {
		t.Fatalf("status %d, output %q; want 1 and the unknown agent", status, out)
	}
	select {
	case line := <-kidLines:
		t.Fatalf("line = %q; want no delivery to kid", line)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestSendCLITextOfAListHasOneLinePerDelivery(t *testing.T) {
	_, _ = twoAgents(t)
	status, out := execute(t, "send", "kid,sis", "hi")
	if status != 0 || strings.Count(out, "sent to ") != 2 || !strings.Contains(out, "sent to kid (") || !strings.Contains(out, "sent to sis (") {
		t.Fatalf("status %d, output %q; want one line per agent", status, out)
	}
}

// listenBeside listens on the claude inbox socket of pid in the
// XDG_RUNTIME_DIR that an earlier agenttest.ListenClaude set, so two agents of
// one test share that directory.
func listenBeside(t *testing.T, pid int) <-chan string {
	t.Helper()
	listener, err := net.Listen("unix", filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "cc-socks", strconv.Itoa(pid)+".sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	lines := make(chan string, 8)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadString('\n')
			_ = conn.Close()
			lines <- line
		}
	}()
	return lines
}
