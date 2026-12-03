package herdr

import (
	"bytes"
	"context"
	"encoding/json"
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
	var body struct {
		Result struct {
			Type string `json:"type"`
			Read struct {
				PaneID string `json:"pane_id"`
				Text   string `json:"text"`
			} `json:"read"`
		} `json:"result"`
	}
	replyBody(t, logs.Bytes(), "pane.read", &body)
	// "token=s3cr3t\n$" is 14 bytes.
	if body.Result.Type != "pane_read" || body.Result.Read.PaneID != "w1:p3" || body.Result.Read.Text != "<text 14 bytes>" {
		t.Fatalf("pane.read reply body = %+v; want type pane_read, pane w1:p3, text <text 14 bytes>", body)
	}
}

// replyBody decodes into body the body of the one "herdr reply" event of
// method in logs, and fails the test when there is not exactly one.
func replyBody(t *testing.T, logs []byte, method string, body any) {
	t.Helper()
	var bodies []string
	for _, line := range bytes.Split(bytes.TrimSpace(logs), []byte("\n")) {
		var event struct {
			Msg    string `json:"msg"`
			Method string `json:"method"`
			Body   string `json:"body"`
		}
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatalf("log line %s: %v", line, err)
		}
		if event.Msg == "herdr reply" && event.Method == method {
			bodies = append(bodies, event.Body)
		}
	}
	if len(bodies) != 1 {
		t.Fatalf("herdr reply events of %s = %d; want 1 in:\n%s", method, len(bodies), logs)
	}
	if err := json.Unmarshal([]byte(bodies[0]), body); err != nil {
		t.Fatalf("reply body %s: %v", bodies[0], err)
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
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	replyBody(t, logs.Bytes(), "pane.read", &body)
	if body.Error.Code != "pane_not_found" || body.Error.Message != "pane w1:p9 not found" {
		t.Fatalf("pane.read reply body = %+v; want the error reply unchanged", body)
	}
}
