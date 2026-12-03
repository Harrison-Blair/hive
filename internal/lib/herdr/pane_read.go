package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// PaneReadParams are the params of pane.read. Lines is the maximum number of
// rows from the most recent end; herdr gives at most 1000.
type PaneReadParams struct {
	PaneID string `json:"pane_id"`
	Source string `json:"source"`
	Format string `json:"format"`
	Lines  int    `json:"lines"`
}

// PaneReadResult is one snapshot of the terminal output of a pane.
type PaneReadResult struct {
	PaneID    string `json:"pane_id"`
	Source    string `json:"source"`
	Format    string `json:"format"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

// PaneRead reads the terminal output of one pane. Its reply log event shows
// the size of the text and not the text, because a terminal can show a secret.
func PaneRead(ctx context.Context, params PaneReadParams, opts ...Option) (PaneReadResult, error) {
	var result struct {
		Type *string        `json:"type"`
		Read PaneReadResult `json:"read"`
	}
	opts = append(opts, withLogReply(readTextSize))
	if err := Call(ctx, "pane.read", params, &result, opts...); err != nil {
		return PaneReadResult{}, err
	}
	if result.Type == nil || *result.Type != "pane_read" {
		return PaneReadResult{}, fmt.Errorf("bad reply: result type %q, want pane_read", stringValue(result.Type))
	}
	return result.Read, nil
}

// readTextSize returns a pane.read reply with the text replaced by
// "<text N bytes>". An error reply stays as it is. A reply that does not
// parse gives a note in place of the reply.
func readTextSize(reply []byte) []byte {
	const unparsed = `"<unparsed pane.read reply>"`
	var parsed struct {
		ID     json.RawMessage `json:"id"`
		Result *struct {
			Type string                     `json:"type"`
			Read map[string]json.RawMessage `json:"read"`
		} `json:"result"`
	}
	if json.Unmarshal(reply, &parsed) != nil {
		return []byte(unparsed)
	}
	if parsed.Result == nil {
		return reply
	}
	read := parsed.Result.Read
	if raw, ok := read["text"]; ok {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return []byte(unparsed)
		}
		read["text"] = json.RawMessage(fmt.Sprintf(`"<text %d bytes>"`, len(text)))
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(map[string]any{"id": parsed.ID, "result": map[string]any{"type": parsed.Result.Type, "read": read}}) != nil {
		return []byte(unparsed)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}
