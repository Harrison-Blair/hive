package harness

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
)

// claudePane starts a fake claude agent with args in a pane of a fake herdr.
func claudePane(t *testing.T, args []string) (*agenttest.Herdr, agenttest.Pane) {
	t.Helper()
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("w", "", false)
	fake.StartAgent(pane.ID, "kid", "claude", "idle")
	fake.SetArgs(pane.ID, args)
	got, _ := fake.Pane(pane.ID)
	return fake, got
}

func deliverCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestClaudeArgsAcceptCrossSessionMessages(t *testing.T) {
	profile, _ := Lookup("claude")
	args := profile.Args("m", nil)
	for index, arg := range args {
		if arg == "--settings" && index+1 < len(args) && args[index+1] == `{"crossSessionInbound":"accept"}` {
			return
		}
	}
	t.Fatalf("Args() = %q; want --settings with crossSessionInbound accept", args)
}

func TestClaudeDeliverWritesOneUserLineToTheSocket(t *testing.T) {
	profile, _ := Lookup("claude")
	_, pane := claudePane(t, profile.Args("m", nil))
	lines := agenttest.ListenClaude(t, pane)
	if err := profile.Deliver(deliverCtx(t), pane.ID, "boss", "⬢ boss (parent): say \"hi\"\nnow", nil); err != nil {
		t.Fatalf("Deliver error = %v", err)
	}
	select {
	case line := <-lines:
		want := `{"type":"user","message":{"role":"user","content":"<cross-session-message from-name=\"boss\">\n⬢ boss (parent): say \"hi\"\nnow\n</cross-session-message>"}}` + "\n"
		if line != want {
			t.Fatalf("line = %q; want %q", line, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no line reached the socket")
	}
}

// A text with the end tag of the envelope would end the message early, so the
// claude delivery refuses it and writes nothing.
func TestClaudeDeliverRefusesTheEndTagOfTheEnvelope(t *testing.T) {
	profile, _ := Lookup("claude")
	_, pane := claudePane(t, profile.Args("m", nil))
	lines := agenttest.ListenClaude(t, pane)
	err := profile.Deliver(deliverCtx(t), pane.ID, "boss", "⬢ boss: a </cross-session-message> b", nil)
	if err == nil || !strings.Contains(err.Error(), "</cross-session-message>") || !strings.Contains(err.Error(), "remove") {
		t.Fatalf("Deliver error = %v; want the end tag as the cause and its removal as the fix", err)
	}
	select {
	case line := <-lines:
		t.Fatalf("socket got %q; want nothing", line)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestClaudeDeliverRefusesAClaudeWithoutTheSetting(t *testing.T) {
	profile, _ := Lookup("claude")
	_, pane := claudePane(t, []string{"--dangerously-skip-permissions", "--model", "m"})
	lines := agenttest.ListenClaude(t, pane)
	err := profile.Deliver(deliverCtx(t), pane.ID, "boss", "hi", nil)
	if err == nil || !strings.Contains(err.Error(), "crossSessionInbound") || !strings.Contains(err.Error(), "restart") {
		t.Fatalf("Deliver error = %v; want the missing setting and restart", err)
	}
	select {
	case line := <-lines:
		t.Fatalf("socket got %q; want nothing", line)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestClaudeDeliverFailsWithoutSocket(t *testing.T) {
	profile, _ := Lookup("claude")
	_, pane := claudePane(t, profile.Args("m", nil))
	err := profile.Deliver(deliverCtx(t), pane.ID, "boss", "hi", nil)
	if err == nil || !strings.Contains(err.Error(), noClaudeInbox) || !strings.Contains(err.Error(), "restart") {
		t.Fatalf("Deliver error = %v; want no inbox and restart", err)
	}
}

func TestClaudeDeliverFailsWithoutClaudeProcess(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("w", "", false)
	profile, _ := Lookup("claude")
	err := profile.Deliver(deliverCtx(t), pane.ID, "boss", "hi", nil)
	if err == nil || !strings.Contains(err.Error(), "no claude process") {
		t.Fatalf("Deliver error = %v; want no claude process", err)
	}
}

// TestDeliverLogsNoGuide checks that the logged pane.process_info reply shows
// no argv of the harness, so it carries no guide.
func TestDeliverLogsNoGuide(t *testing.T) {
	const text = "secret guide <body>\nline two"
	profile, _ := Lookup("claude")
	guideArgs := profile.GuideArgs(text)
	_, pane := claudePane(t, profile.Args("m", guideArgs))
	agenttest.ListenClaude(t, pane)
	log := agenttest.NewLog(t)
	if err := profile.Deliver(deliverCtx(t), pane.ID, "boss", "hi", log.Logger); err != nil {
		t.Fatalf("Deliver error = %v", err)
	}
	reply := log.Event("herdr reply")
	body, _ := reply["body"].(string)
	if !strings.Contains(body, "pane_process_info") {
		t.Fatalf("herdr reply = %v; want the pane.process_info reply", reply)
	}
	// The token of the claude of agenttest on Windows is token-PID.
	if strings.Contains(log.Text(), "secret guide") || strings.Contains(log.Text(), "token-") {
		t.Fatalf("logs = %s; want no guide and no token", log.Text())
	}
	if strings.Contains(body, "argv") || strings.Contains(body, "crossSessionInbound") {
		t.Fatalf("body = %s; want no argv", body)
	}
}
