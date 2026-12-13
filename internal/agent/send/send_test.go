package send

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/lib/harness"
	"github.com/Harrison-Blair/hive/internal/lib/output"
)

func sendRun(t *testing.T, home string, options Options) output.Envelope {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return Run(ctx, home, options)
}

func errorText(envelope output.Envelope) string {
	if envelope.Error == nil {
		return ""
	}
	return envelope.Error.(string)
}

// setup makes a claude target agent "kid" with an inbox socket and a caller
// pane with the record "boss". It returns the lines that reach the socket.
func setup(t *testing.T) (*agenttest.Herdr, string, string, string, <-chan string) {
	t.Helper()
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	_, bossPane := fake.AddWorkspace("mine", "", false)
	kidPane := fake.AddPane("w1", "")
	for _, record := range []agent.Record{{Name: "boss", Pane: bossPane.ID, Harness: "claude"}, {Name: "kid", Pane: kidPane.ID, Harness: "claude"}} {
		if err := agent.Save(home, record); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := harness.Lookup("claude")
	if err != nil {
		t.Fatal(err)
	}
	fake.StartAgent(kidPane.ID, "kid", "claude", "idle")
	fake.SetArgs(kidPane.ID, profile.Args("m", nil))
	return fake, home, bossPane.ID, kidPane.ID, agenttest.ListenClaude(t, kidPane.PID)
}

// received returns the decoded content of each message line that reached
// lines.
func received(t *testing.T, lines <-chan string) []string {
	t.Helper()
	var out []string
	for {
		select {
		case line := <-lines:
			const prefix, suffix = `{"type":"user","message":{"role":"user","content":`, "}}\n"
			if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, suffix) {
				t.Fatalf("line = %q; want one user message line", line)
			}
			var content string
			if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(line, prefix), suffix)), &content); err != nil {
				t.Fatalf("line = %q: %v", line, err)
			}
			out = append(out, content)
		case <-time.After(200 * time.Millisecond):
			return out
		}
	}
}

// noTyping fails when send typed into a pane.
func noTyping(t *testing.T, fake *agenttest.Herdr) {
	t.Helper()
	for _, method := range []string{"agent.prompt", "pane.send_input", "pane.send_text"} {
		if got := fake.Requests(method); len(got) != 0 {
			t.Fatalf("%s calls = %d; send must not type into a pane", method, len(got))
		}
	}
}

func TestSendDeliversThroughTheHarnessSocket(t *testing.T) {
	fake, home, bossPane, kidPane, lines := setup(t)
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hello there", CallerPane: bossPane})
	if envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := received(t, lines); !slices.Equal(got, []string{"<cross-session-message from-name=\"boss\">\n⬢ boss: hello there\n</cross-session-message>"}) {
		t.Fatalf("messages = %q", got)
	}
	noTyping(t, fake)
	if result := envelope.Result.(Result); result.Pane != kidPane || result.Sender != "boss" {
		t.Fatalf("result = %+v", result)
	}
}

// adopt sets the record "boss" as the parent of the target "kid".
func adopt(t *testing.T, home, kidPane string) {
	t.Helper()
	if err := agent.Save(home, agent.Record{Name: "kid", Pane: kidPane, Parent: "boss", Harness: "claude"}); err != nil {
		t.Fatal(err)
	}
}

// The delivered text marks the parent of the target. The result keeps the
// plain name.
func TestSendMarksTheParentOfTheTarget(t *testing.T) {
	_, home, bossPane, kidPane, lines := setup(t)
	adopt(t, home, kidPane)
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", CallerPane: bossPane})
	if envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := received(t, lines); !slices.Equal(got, []string{"<cross-session-message from-name=\"boss\">\n⬢ boss (parent): hi\n</cross-session-message>"}) {
		t.Fatalf("messages = %q", got)
	}
	if result := envelope.Result.(Result); result.Sender != "boss" {
		t.Fatalf("result = %+v; want the sender boss with no mark", result)
	}
}

// A sibling has the same parent as the target. It is not the parent.
func TestSendDoesNotMarkASibling(t *testing.T) {
	fake, home, _, kidPane, lines := setup(t)
	adopt(t, home, kidPane)
	sisPane := fake.AddPane("w1", "")
	if err := agent.Save(home, agent.Record{Name: "sis", Pane: sisPane.ID, Parent: "boss", Harness: "claude"}); err != nil {
		t.Fatal(err)
	}
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", CallerPane: sisPane.ID})
	if envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := received(t, lines); !slices.Equal(got, []string{"<cross-session-message from-name=\"sis\">\n⬢ sis: hi\n</cross-session-message>"}) {
		t.Fatalf("messages = %q", got)
	}
}

// The target "kid" has an empty Parent, and a caller with no record has an
// empty name. The two empty values must not give the parent mark.
func TestSendWithoutCallerRecordIsUnregistered(t *testing.T) {
	_, home, _, _, lines := setup(t)
	for _, caller := range []string{"", "w9:p9"} {
		envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", CallerPane: caller})
		if envelope.Outcome != "ok" {
			t.Fatalf("envelope = %+v", envelope)
		}
		if result := envelope.Result.(Result); result.Sender != "unregistered" {
			t.Fatalf("result = %+v; want the sender unregistered", result)
		}
	}
	if got := received(t, lines); !slices.Equal(got, []string{"<cross-session-message from-name=\"unregistered\">\n⬢ unregistered: hi\n</cross-session-message>", "<cross-session-message from-name=\"unregistered\">\n⬢ unregistered: hi\n</cross-session-message>"}) {
		t.Fatalf("messages = %q", got)
	}
}

// A caller with no record is not the parent of a target that has a parent.
func TestSendWithoutCallerRecordToAChildIsUnregistered(t *testing.T) {
	_, home, _, kidPane, lines := setup(t)
	adopt(t, home, kidPane)
	if envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", CallerPane: ""}); envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := received(t, lines); !slices.Equal(got, []string{"<cross-session-message from-name=\"unregistered\">\n⬢ unregistered: hi\n</cross-session-message>"}) {
		t.Fatalf("messages = %q", got)
	}
}

func TestSendFailsClearlyWithoutTheNativePath(t *testing.T) {
	fake, home, bossPane, kidPane, lines := setup(t)
	fake.SetArgs(kidPane, []string{"--dangerously-skip-permissions"})
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", CallerPane: bossPane})
	if envelope.Outcome != "failed" || envelope.Phase != "deliver" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if text := errorText(envelope); !strings.Contains(text, "agent kid") || !strings.Contains(text, "restart") {
		t.Fatalf("error = %q; want the agent and the fix", text)
	}
	if got := received(t, lines); len(got) != 0 {
		t.Fatalf("messages = %q; want none", got)
	}
	noTyping(t, fake)
}

func TestSendUnknownName(t *testing.T) {
	fake, home, bossPane, _, _ := setup(t)
	envelope := sendRun(t, home, Options{Name: "ghost", Text: "hi", CallerPane: bossPane})
	if envelope.Outcome != "failed" || !strings.Contains(errorText(envelope), "unknown agent: ghost") {
		t.Fatalf("envelope = %+v", envelope)
	}
	noTyping(t, fake)
}

func TestSendGonePane(t *testing.T) {
	fake, home, bossPane, kidPane, _ := setup(t)
	fake.ClosePane(kidPane)
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", CallerPane: bossPane})
	if envelope.Outcome != "failed" || !strings.Contains(errorText(envelope), "gone") || !strings.Contains(errorText(envelope), kidPane) {
		t.Fatalf("envelope = %+v", envelope)
	}
}

// A harness that queues messages behind a dialog takes the message.
func TestSendDeliversToABlockedTarget(t *testing.T) {
	fake, home, bossPane, kidPane, lines := setup(t)
	fake.SetStatus(kidPane, "blocked")
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", CallerPane: bossPane})
	if envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := received(t, lines); !slices.Equal(got, []string{"<cross-session-message from-name=\"boss\">\n⬢ boss: hi\n</cross-session-message>"}) {
		t.Fatalf("messages = %q", got)
	}
}

func TestSendEmptyText(t *testing.T) {
	_, home, bossPane, _, _ := setup(t)
	envelope := sendRun(t, home, Options{Name: "kid", Text: " ", CallerPane: bossPane})
	if envelope.Outcome != "failed" || !strings.Contains(errorText(envelope), "TEXT") {
		t.Fatalf("envelope = %+v", envelope)
	}
}

func untilOf(t *testing.T, request agenttest.Request) []string {
	t.Helper()
	until := []string{}
	raw, _ := request.Params["until"].([]any)
	for _, status := range raw {
		until = append(until, status.(string))
	}
	slices.Sort(until)
	return until
}

func TestSendWaitWaitsForTheTurnToStartAndEnd(t *testing.T) {
	fake, home, bossPane, _, lines := setup(t)
	fake.WaitStatus = "done"
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", Wait: true, CallerPane: bossPane})
	if envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := received(t, lines); len(got) != 1 {
		t.Fatalf("messages = %q", got)
	}
	waits := fake.Requests("agent.wait")
	if len(waits) != 2 {
		t.Fatalf("agent.wait calls = %d; want 2", len(waits))
	}
	if got := untilOf(t, waits[0]); !slices.Equal(got, []string{"working"}) {
		t.Fatalf("first until = %q; want working", got)
	}
	if got := untilOf(t, waits[1]); !slices.Equal(got, []string{"blocked", "done", "idle"}) {
		t.Fatalf("second until = %q", got)
	}
	if result := envelope.Result.(Result); result.Status != "done" {
		t.Fatalf("result = %+v, want status done", result)
	}
}

func TestSendWaitUsesCurrentIDOfMovedPane(t *testing.T) {
	fake, home, bossPane, current, lines := setup(t)
	const retired = "w2:p1"
	adopt(t, home, retired)
	fake.PaneAliases = map[string]string{retired: current}
	fake.WaitStatus = "done"

	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", Wait: true, CallerPane: bossPane})
	waits := fake.Requests("agent.wait")
	if len(waits) != 2 || waits[0].Params["target"] != current || waits[1].Params["target"] != current {
		t.Fatalf("agent.wait calls = %+v; want both targets %s; envelope = %+v", waits, current, envelope)
	}
	want := Result{Name: "kid", Pane: retired, Sender: "boss", Status: "done"}
	if envelope.Outcome != "ok" || envelope.Phase != "complete" || envelope.Result != want {
		t.Fatalf("envelope = %+v; want ok with %+v", envelope, want)
	}
	if len(envelope.Effects) != 1 || envelope.Effects[0].Path != retired {
		t.Fatalf("effects = %+v; want one delivery to %s", envelope.Effects, retired)
	}
	if got := fake.Requests("pane.process_info"); len(got) != 1 || got[0].Params["pane_id"] != retired {
		t.Fatalf("pane.process_info calls = %+v; want delivery via %s", got, retired)
	}
	if got := received(t, lines); !slices.Equal(got, []string{"<cross-session-message from-name=\"boss\">\n⬢ boss (parent): hi\n</cross-session-message>"}) {
		t.Fatalf("messages = %q", got)
	}
	if record, err := agent.Load(home, "kid"); err != nil || record.Pane != retired {
		t.Fatalf("record = %+v, error = %v; want pane %s", record, err, retired)
	}
}

func TestSendWaitEndsBlocked(t *testing.T) {
	fake, home, bossPane, kidPane, _ := setup(t)
	fake.SetStatus(kidPane, "blocked")
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", Wait: true, CallerPane: bossPane})
	if envelope.Outcome != "partial" || !strings.Contains(errorText(envelope), "blocked") || !strings.Contains(errorText(envelope), kidPane) {
		t.Fatalf("envelope = %+v", envelope)
	}
}

// An idle agent that starts no turn may not have taken the message, so the
// old idle status must not count as the end of its turn.
func TestSendWaitWithoutATurnIsPartial(t *testing.T) {
	fake, home, bossPane, _, _ := setup(t)
	fake.NoTurn = true
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", Wait: true, CallerPane: bossPane})
	if envelope.Outcome != "partial" || envelope.Phase != "wait" || !strings.Contains(errorText(envelope), "did not start a turn") {
		t.Fatalf("envelope = %+v", envelope)
	}
}

// A busy agent queues the message. The end of its current turn can come
// before a second turn handles the message, so hive cannot report ok.
func TestSendWaitOnABusyAgentIsPartial(t *testing.T) {
	fake, home, bossPane, kidPane, lines := setup(t)
	fake.SetStatus(kidPane, "working")
	fake.WaitStatus = "idle"
	envelope := sendRun(t, home, Options{Name: "kid", Text: "hi", Wait: true, CallerPane: bossPane})
	if envelope.Outcome != "partial" || envelope.Phase != "wait" || !strings.Contains(errorText(envelope), "cannot tell") {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := received(t, lines); len(got) != 1 {
		t.Fatalf("messages = %q; want the message delivered", got)
	}
	waits := fake.Requests("agent.wait")
	if len(waits) != 1 || !slices.Equal(untilOf(t, waits[0]), []string{"blocked", "done", "idle"}) {
		t.Fatalf("agent.wait calls = %+v; want one wait for the end of the turn", waits)
	}
	if result := envelope.Result.(Result); result.Status != "idle" {
		t.Fatalf("result = %+v, want status idle", result)
	}
}

// addClaude adds a claude agent with the record name and parent, and an
// inbox socket. It returns its pane ID and the lines that reach the socket.
func addClaude(t *testing.T, fake *agenttest.Herdr, home, name, parent string) (string, <-chan string) {
	t.Helper()
	pane := fake.AddPane("w1", "")
	if err := agent.Save(home, agent.Record{Name: name, Pane: pane.ID, Parent: parent, Harness: "claude"}); err != nil {
		t.Fatal(err)
	}
	profile, err := harness.Lookup("claude")
	if err != nil {
		t.Fatal(err)
	}
	fake.StartAgent(pane.ID, name, "claude", "idle")
	fake.SetArgs(pane.ID, profile.Args("m", nil))
	return pane.ID, listenBeside(t, "cc-socks", pane.PID)
}

// addPi adds a pi agent with the record name and no parent, and an inbox
// socket. It returns the lines that reach the socket.
func addPi(t *testing.T, fake *agenttest.Herdr, home, name string) <-chan string {
	t.Helper()
	pane := fake.AddPane("w1", "")
	if err := agent.Save(home, agent.Record{Name: name, Pane: pane.ID, Harness: "pi"}); err != nil {
		t.Fatal(err)
	}
	fake.StartAgent(pane.ID, name, "pi", "idle")
	return listenBeside(t, "hive-pi", pane.PID)
}

// listenBeside listens on the inbox socket of pid in the directory sub of the
// XDG_RUNTIME_DIR that an earlier agenttest.ListenClaude set, so two agents of
// one test share that directory.
func listenBeside(t *testing.T, sub string, pid int) <-chan string {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), sub)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", filepath.Join(dir, strconv.Itoa(pid)+".sock"))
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

func listRun(t *testing.T, home string, names []string, options Options) output.Envelope {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return RunList(ctx, home, names, options)
}

// Each target of a list gets its own label: the parent mark depends on the
// Parent of that target.
func TestSendListDeliversToEachTargetWithItsOwnMark(t *testing.T) {
	fake, home, bossPane, kidPane, kidLines := setup(t)
	adopt(t, home, kidPane)
	otherPane, otherLines := addClaude(t, fake, home, "other", "")
	envelope := listRun(t, home, []string{"other", "kid"}, Options{Text: "hi", CallerPane: bossPane})
	if envelope.Outcome != "ok" || envelope.Phase != "complete" || envelope.Error != nil {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := received(t, kidLines); !slices.Equal(got, []string{"<cross-session-message from-name=\"boss\">\n⬢ boss (parent): hi\n</cross-session-message>"}) {
		t.Fatalf("kid messages = %q", got)
	}
	if got := received(t, otherLines); !slices.Equal(got, []string{"<cross-session-message from-name=\"boss\">\n⬢ boss: hi\n</cross-session-message>"}) {
		t.Fatalf("other messages = %q", got)
	}
	noTyping(t, fake)
	want := []Entry{
		{Name: "other", Pane: otherPane, Sender: "boss", Status: "idle", Outcome: "ok"},
		{Name: "kid", Pane: kidPane, Sender: "boss", Status: "idle", Outcome: "ok"},
	}
	if got := envelope.Result.([]Entry); !slices.Equal(got, want) {
		t.Fatalf("result = %+v; want %+v", got, want)
	}
	if len(envelope.Effects) != 2 || envelope.Effects[0].Path != otherPane || envelope.Effects[1].Path != kidPane {
		t.Fatalf("effects = %+v; want one per target in the order of the list", envelope.Effects)
	}
}

// Hive sends in the order of the list.
func TestSendListSendsInTheOrderOfTheList(t *testing.T) {
	fake, home, bossPane, kidPane, _ := setup(t)
	otherPane, _ := addClaude(t, fake, home, "other", "")
	if envelope := listRun(t, home, []string{"other", "kid"}, Options{Text: "hi", CallerPane: bossPane}); envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	var order []string
	for _, request := range fake.Requests("pane.process_info") {
		order = append(order, request.Params["pane_id"].(string))
	}
	if !slices.Equal(order, []string{otherPane, kidPane}) {
		t.Fatalf("process_info order = %q; want %q", order, []string{otherPane, kidPane})
	}
}

// A name with no record fails the whole send before any delivery.
func TestSendListUnknownNameSendsNothing(t *testing.T) {
	fake, home, bossPane, _, lines := setup(t)
	envelope := listRun(t, home, []string{"kid", "nope"}, Options{Text: "hi", CallerPane: bossPane})
	if envelope.Outcome != "failed" || envelope.Phase != "agent" || errorText(envelope) != "unknown agent: nope" || envelope.Result != nil {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := received(t, lines); len(got) != 0 {
		t.Fatalf("messages = %q; want none", got)
	}
	noTyping(t, fake)
}

func TestSendListEmptyTextSendsNothing(t *testing.T) {
	fake, home, bossPane, _, lines := setup(t)
	_, otherLines := addClaude(t, fake, home, "other", "")
	envelope := listRun(t, home, []string{"kid", "other"}, Options{Text: " ", CallerPane: bossPane})
	if envelope.Outcome != "failed" || envelope.Phase != "validate" || !strings.Contains(errorText(envelope), "TEXT") {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := append(received(t, lines), received(t, otherLines)...); len(got) != 0 {
		t.Fatalf("messages = %q; want none", got)
	}
}

// A failed delivery does not stop the next one. One ok and one failed
// delivery give the outcome partial.
func TestSendListOneFailureIsPartial(t *testing.T) {
	fake, home, bossPane, kidPane, kidLines := setup(t)
	fake.SetArgs(kidPane, []string{"--dangerously-skip-permissions"})
	otherPane, otherLines := addClaude(t, fake, home, "other", "")
	envelope := listRun(t, home, []string{"kid", "other"}, Options{Text: "hi", CallerPane: bossPane})
	if envelope.Outcome != "partial" || envelope.Phase != "deliver" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if text := errorText(envelope); !strings.Contains(text, "agent kid") || !strings.Contains(text, "restart") {
		t.Fatalf("error = %q; want the failed agent and the fix", text)
	}
	if got := received(t, kidLines); len(got) != 0 {
		t.Fatalf("kid messages = %q; want none", got)
	}
	if got := received(t, otherLines); !slices.Equal(got, []string{"<cross-session-message from-name=\"boss\">\n⬢ boss: hi\n</cross-session-message>"}) {
		t.Fatalf("other messages = %q", got)
	}
	entries := envelope.Result.([]Entry)
	if len(entries) != 2 {
		t.Fatalf("result = %+v", entries)
	}
	failed, ok := entries[0], entries[1]
	if failed.Name != "kid" || failed.Pane != kidPane || failed.Sender != "boss" || failed.Outcome != "failed" || !strings.Contains(fmt.Sprint(failed.Error), "restart") {
		t.Fatalf("first entry = %+v; want kid failed with the fix", failed)
	}
	if ok != (Entry{Name: "other", Pane: otherPane, Sender: "boss", Status: "idle", Outcome: "ok"}) {
		t.Fatalf("second entry = %+v", ok)
	}
	if len(envelope.Effects) != 1 || envelope.Effects[0].Path != otherPane {
		t.Fatalf("effects = %+v; want only the delivery to other", envelope.Effects)
	}
}

func TestSendListEachFailureIsFailed(t *testing.T) {
	fake, home, bossPane, kidPane, _ := setup(t)
	otherPane, _ := addClaude(t, fake, home, "other", "")
	fake.ClosePane(kidPane)
	fake.ClosePane(otherPane)
	envelope := listRun(t, home, []string{"kid", "other"}, Options{Text: "hi", CallerPane: bossPane})
	if envelope.Outcome != "failed" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if text := errorText(envelope); !strings.Contains(text, kidPane) || !strings.Contains(text, otherPane) {
		t.Fatalf("error = %q; want both failures", text)
	}
	for _, entry := range envelope.Result.([]Entry) {
		if entry.Outcome != "failed" || entry.Error == nil {
			t.Fatalf("entry = %+v; want failed", entry)
		}
	}
}

// A caller with no record is unregistered for each target, also for a
// target with a parent.
func TestSendListWithoutCallerRecordIsUnregistered(t *testing.T) {
	fake, home, _, kidPane, kidLines := setup(t)
	adopt(t, home, kidPane)
	_, otherLines := addClaude(t, fake, home, "other", "")
	envelope := listRun(t, home, []string{"kid", "other"}, Options{Text: "hi"})
	if envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	for _, lines := range []<-chan string{kidLines, otherLines} {
		if got := received(t, lines); !slices.Equal(got, []string{"<cross-session-message from-name=\"unregistered\">\n⬢ unregistered: hi\n</cross-session-message>"}) {
			t.Fatalf("messages = %q", got)
		}
	}
	for _, entry := range envelope.Result.([]Entry) {
		if entry.Sender != "unregistered" {
			t.Fatalf("entry = %+v; want the sender unregistered", entry)
		}
	}
}

func TestTextOfAListShowsEachDelivery(t *testing.T) {
	envelope := output.Envelope{Outcome: "partial", Result: []Entry{
		{Name: "kid", Pane: "w1:p2", Status: "idle", Outcome: "ok"},
		{Name: "other", Pane: "w1:p3", Outcome: "failed", Error: "agent other is gone"},
		{Name: "sis", Pane: "w1:p4", Status: "working", Outcome: "ok"},
	}}
	const want = "sent to kid (w1:p2): idle\nsent to sis (w1:p4): working\n"
	if got := Text(envelope); got != want {
		t.Fatalf("text = %q; want %q", got, want)
	}
}

// A caller with no record gives the name unregistered in the envelope.
func TestSendWithoutCallerRecordNamesUnregisteredInTheEnvelope(t *testing.T) {
	_, home, _, _, lines := setup(t)
	if envelope := sendRun(t, home, Options{Name: "kid", Text: "first\nsecond", CallerPane: ""}); envelope.Outcome != "ok" {
		t.Fatalf("envelope = %+v", envelope)
	}
	select {
	case line := <-lines:
		want := `{"type":"user","message":{"role":"user","content":"<cross-session-message from-name=\"unregistered\">\n⬢ unregistered: first\nsecond\n</cross-session-message>"}}` + "\n"
		if line != want {
			t.Fatalf("line = %q; want %q", line, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no line reached the socket")
	}
}

// The end tag of the envelope in TEXT fails the claude delivery. It is not a
// usage error, and the socket gets nothing.
func TestSendRefusesTheEndTagForClaude(t *testing.T) {
	_, home, bossPane, _, lines := setup(t)
	envelope := sendRun(t, home, Options{Name: "kid", Text: "a </cross-session-message> b", CallerPane: bossPane})
	if envelope.Outcome != "failed" || envelope.Phase != "deliver" || !strings.Contains(errorText(envelope), "</cross-session-message>") {
		t.Fatalf("envelope = %+v; want a failed delivery that names the end tag", envelope)
	}
	if got := received(t, lines); len(got) != 0 {
		t.Fatalf("messages = %q; want none", got)
	}
}

// In a list send, the end tag fails only the claude target. A pi target gets
// the text, and the outcome is partial.
func TestSendListEndTagFailsOnlyTheClaudeTarget(t *testing.T) {
	fake, home, bossPane, _, kidLines := setup(t)
	piLines := addPi(t, fake, home, "piper")
	envelope := listRun(t, home, []string{"kid", "piper"}, Options{Text: "a </cross-session-message> b", CallerPane: bossPane})
	if envelope.Outcome != "partial" || envelope.Phase != "deliver" || !strings.Contains(errorText(envelope), "agent kid") {
		t.Fatalf("envelope = %+v; want partial with the failure of kid", envelope)
	}
	if got := received(t, kidLines); len(got) != 0 {
		t.Fatalf("kid messages = %q; want none", got)
	}
	select {
	case line := <-piLines:
		if want := `{"text":"⬢ boss: a \u003c/cross-session-message\u003e b"}` + "\n"; line != want {
			t.Fatalf("piper line = %q; want %q", line, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no line reached the pi socket")
	}
}
