// Package read reads the last terminal lines of one agent by name.
package read

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/lib/herdr"
	"github.com/Harrison-Blair/hive/internal/lib/output"
)

// Options holds the values of one read.
type Options struct {
	Name string
	// Lines is the maximum number of terminal lines, from 1 to 1000.
	Lines  int
	Logger *slog.Logger
}

// Result is the terminal text of the agent.
type Result struct {
	Name      string `json:"name"`
	Pane      string `json:"pane"`
	Lines     int    `json:"lines"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

// Run reads at most Lines recent lines of the pane of the agent of the record
// Name, with soft wraps joined and no escape sequences.
func Run(ctx context.Context, home string, options Options) output.Envelope {
	logger := agent.Logger(options.Logger)
	envelope := run(ctx, home, options, logger)
	attrs := []any{"command", "agent read", "target", options.Name, "outcome", envelope.Outcome}
	if envelope.Error != nil {
		attrs = append(attrs, "error", fmt.Sprint(envelope.Error))
	}
	logger.Debug("agent read", attrs...)
	return envelope
}

func run(ctx context.Context, home string, options Options, logger *slog.Logger) output.Envelope {
	record, err := agent.Load(home, options.Name)
	if errors.Is(err, agent.ErrNotFound) {
		return output.Failed("agent", "unknown agent: "+options.Name)
	}
	if err != nil {
		return output.Failed("agent", err.Error())
	}
	read, err := herdr.PaneRead(ctx, herdr.PaneReadParams{PaneID: record.Pane, Source: "recent_unwrapped", Format: "text", Lines: options.Lines}, herdr.WithLogger(logger))
	if err != nil {
		if agent.IsCode(err, herdr.CodePaneNotFound) {
			return output.Failed("agent", fmt.Sprintf("agent %s is gone: herdr has no pane %s", record.Name, record.Pane))
		}
		return output.Failed("read", fmt.Sprintf("agent %s in pane %s: %s", record.Name, record.Pane, err))
	}
	result := Result{Name: record.Name, Pane: record.Pane, Lines: options.Lines, Text: read.Text, Truncated: read.Truncated}
	return output.Envelope{Outcome: output.OutcomeOK, Phase: "complete", Effects: []output.Effect{}, Error: nil, Result: result}
}

// Text renders the pane text of one read, with one newline at the end when
// the pane text has none.
func Text(envelope output.Envelope) string {
	result, ok := envelope.Result.(Result)
	if !ok || envelope.Outcome != output.OutcomeOK {
		return ""
	}
	if strings.HasSuffix(result.Text, "\n") {
		return result.Text
	}
	return result.Text + "\n"
}
