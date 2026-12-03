package herdr

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestPaneReadRequestAndReply(t *testing.T) {
	server := newFakeServer(t)
	server.scriptResult("pane.read", `{"type":"pane_read","read":{"pane_id":"w1:p3","workspace_id":"w1","tab_id":"w1:t2","source":"recent_unwrapped","format":"text","text":"marker-42\n$","revision":0,"truncated":true}}`)
	read, err := PaneRead(context.Background(), PaneReadParams{PaneID: "w1:p3", Source: "recent_unwrapped", Format: "text", Lines: 5})
	if err != nil {
		t.Fatalf("PaneRead error = %v", err)
	}
	if read.Text != "marker-42\n$" || !read.Truncated {
		t.Fatalf("read = %#v", read)
	}
	requests := server.recorded("pane.read")
	if want := `{"pane_id":"w1:p3","source":"recent_unwrapped","format":"text","lines":5}`; len(requests) != 1 || requests[0].Params != want {
		t.Fatalf("requests = %#v; want params %s", requests, want)
	}
}

func TestPaneReadRejectsWrongType(t *testing.T) {
	server := newFakeServer(t)
	server.scriptResult("pane.read", `{"type":"pane_info","read":{}}`)
	if _, err := PaneRead(context.Background(), PaneReadParams{PaneID: "w1:p3", Source: "recent_unwrapped", Format: "text", Lines: 5}); err == nil {
		t.Fatalf("PaneRead error = nil; want a bad reply")
	}
}

// A terminal can show a secret, so the reply log event shows the size of the
// text and not the text.
func TestPaneReadLogsTheSizeAndNotTheText(t *testing.T) {
	server := newFakeServer(t)
	server.scriptResult("pane.read", `{"type":"pane_read","read":{"pane_id":"w1:p3","workspace_id":"w1","tab_id":"w1:t2","source":"recent_unwrapped","format":"text","text":"token=s3cr3t\n$","revision":0,"truncated":false}}`)
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	read, err := PaneRead(context.Background(), PaneReadParams{PaneID: "w1:p3", Source: "recent_unwrapped", Format: "text", Lines: 5}, WithLogger(logger))
	if err != nil {
		t.Fatalf("PaneRead error = %v", err)
	}
	if read.Text != "token=s3cr3t\n$" {
		t.Fatalf("text = %q; want it unchanged in the result", read.Text)
	}
	text := logs.String()
	if strings.Contains(text, "s3cr3t") {
		t.Fatalf("logs = %s; want no pane text", text)
	}
	// "token=s3cr3t\n$" is 14 bytes.
	for _, want := range []string{"herdr reply", "pane_read", "<text 14 bytes>"} {
		if !strings.Contains(text, want) {
			t.Fatalf("logs = %s; want %s", text, want)
		}
	}
}

func TestPaneReadKeepsAnErrorReplyInTheLog(t *testing.T) {
	server := newFakeServer(t)
	server.scriptError("pane.read", "pane_not_found", "pane w1:p9 not found")
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	_, err := PaneRead(context.Background(), PaneReadParams{PaneID: "w1:p9", Source: "recent_unwrapped", Format: "text", Lines: 5}, WithLogger(logger))
	if err == nil {
		t.Fatal("PaneRead error = nil; want pane_not_found")
	}
	if !strings.Contains(logs.String(), "pane w1:p9 not found") {
		t.Fatalf("logs = %s; want the error reply", logs.String())
	}
}
