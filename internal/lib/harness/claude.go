package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Harrison-Blair/hive/internal/guide"
)

// claudeProfile is the native profile of Claude Code.
type claudeProfile struct{}

func (claudeProfile) Kind() string { return "claude" }

func (claudeProfile) Args(model string, extra []string) []string {
	args := []string{"--dangerously-skip-permissions", "--settings", claudeInbound}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args, extra...)
}

func (claudeProfile) StartTimeout() time.Duration { return 120 * time.Second }
func (claudeProfile) ReadyTimeout() time.Duration { return 120 * time.Second }
func (claudeProfile) ProcessNames() []string      { return []string{"claude"} }

// GuideArgs appends the guide to the system prompt of Claude Code. Each
// newline of the guide becomes the two characters \n.
func (claudeProfile) GuideArgs(text string) []string {
	if text == "" {
		return nil
	}
	return []string{"--append-system-prompt", guide.OneLine(text)}
}

// Trust gives the trust method of Claude Code 2.1.307. CLAUDE_CODE_SANDBOXED=1
// makes the workspace trust check pass for this process only. Claude Code
// writes no trust record to ~/.claude.json, so a later start without the
// value shows the dialog again.
func (claudeProfile) Trust() Trust {
	return Trust{Version: "2.1.307", Env: []string{"CLAUDE_CODE_SANDBOXED=1"}}
}

// claudeEndTag ends the cross-session message envelope of Claude Code.
const claudeEndTag = "</cross-session-message>"

// Deliver writes text as one user message line to the inbox socket of the
// Claude Code process in pane. Claude Code shows it as a message from another
// session. It starts a turn when the session is idle, and it queues the
// message while a turn runs or a dialog is open.
//
// The content of the line is text in the cross-session message envelope, with
// sender as from-name. Claude Code then shows the message in the pane as one
// line that the user can expand, and the model still gets all of text. The
// envelope is an internal format of Claude Code, seen in version 2.1.335.
// When a later version changes that format, the pane shows the tags and the
// full text. A text with the end tag would end the envelope early, so
// Deliver refuses it.
func (p claudeProfile) Deliver(ctx context.Context, paneID, sender, text string, logger *slog.Logger) error {
	if strings.Contains(text, claudeEndTag) {
		return fmt.Errorf("the text contains %s, the end tag of the Claude Code message envelope: remove that tag from the text", claudeEndTag)
	}
	process, err := harnessProcess(ctx, p, paneID, logger)
	if err != nil {
		return err
	}
	if !hasArgPair(process.Argv, "--settings", claudeInbound) {
		return fmt.Errorf("claude process %d was started without --settings %s: restart the agent", process.PID, claudeInbound)
	}
	// Claude Code 2.1.314 binds $XDG_RUNTIME_DIR/cc-socks/<pid>.sock, and
	// falls back to /tmp/cc-socks-<uid> when it cannot use that directory.
	path, err := socketPath("cc-socks", process.PID, filepath.Join(os.TempDir(), "cc-socks-"+strconv.Itoa(os.Getuid())))
	if err != nil {
		return fmt.Errorf("%w: restart the agent", err)
	}
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	content := "<cross-session-message from-name=\"" + sender + "\">\n" + text + "\n" + claudeEndTag
	// Keep < and > as they are, as Claude Code writes them.
	var line bytes.Buffer
	encoder := json.NewEncoder(&line)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(struct {
		Type    string  `json:"type"`
		Message message `json:"message"`
	}{"user", message{"user", content}}); err != nil {
		return err
	}
	if err := writeLine(ctx, path, bytes.TrimSuffix(line.Bytes(), []byte("\n"))); err != nil {
		return fmt.Errorf("write to the message socket %s: %w", path, err)
	}
	return nil
}

// InboxArgs returns nil: the native message path of Claude Code needs no file.
func (claudeProfile) InboxArgs(string) ([]string, error) { return nil, nil }

// claudeModelArgs start Claude Code for one initialize exchange: with the
// login kept, no settings file, no tool, no MCP server, and no saved session.
var claudeModelArgs = []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
	"--no-session-persistence", "--tools", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--setting-sources", ""}

// claudeRequestID is the request ID of the initialize control request.
const claudeRequestID = "hive-models-1"

// Models sends one initialize control request to Claude Code and returns the
// models of its control response, in the order of Claude Code. The text of a
// row is its full model ID, resolvedModel. It is value when resolvedModel is
// absent or empty, or when value starts with resolvedModel, for example
// claude-fable-5-2[1m]. A row with the text of an earlier row is dropped.
func (claudeProfile) Models(ctx context.Context, logger *slog.Logger) ([]string, error) {
	return discover(ctx, logger, "claude", claudeModelArgs, claudeTalk)
}

func claudeTalk(ex *exchange) ([]string, error) {
	request := map[string]any{"type": "control_request", "request_id": claudeRequestID, "request": map[string]string{"subtype": "initialize"}}
	if err := ex.send(request); err != nil {
		return nil, err
	}
	raw, err := ex.await(func(raw json.RawMessage) bool {
		var reply struct {
			Response struct {
				RequestID string `json:"request_id"`
			} `json:"response"`
		}
		// A value of another form has no request ID.
		_ = json.Unmarshal(raw, &reply)
		return reply.Response.RequestID == claudeRequestID
	})
	if err != nil {
		return nil, err
	}
	var answer struct {
		Response struct {
			Subtype  string `json:"subtype"`
			Error    string `json:"error"`
			Response struct {
				Models []struct {
					Value         string `json:"value"`
					ResolvedModel string `json:"resolvedModel"`
				} `json:"models"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, errors.New("the initialize reply has an unknown form")
	}
	if answer.Response.Subtype != "success" {
		return nil, fmt.Errorf("initialize failed: %s", answer.Response.Error)
	}
	var models []string
	for _, row := range answer.Response.Response.Models {
		// An absent or empty resolvedModel is a prefix of each value.
		text := row.ResolvedModel
		if strings.HasPrefix(row.Value, text) {
			text = row.Value
		}
		if text == "" {
			return nil, errors.New("a model row has no name")
		}
		if !slices.Contains(models, text) {
			models = append(models, text)
		}
	}
	if len(models) == 0 {
		return nil, errors.New("the reply has no models")
	}
	return models, nil
}
