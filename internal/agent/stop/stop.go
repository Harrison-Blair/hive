// Package stop stops one agent that has a hive record, or each agent that it
// started.
package stop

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

// Options holds the values of one stop.
type Options struct {
	Name string
	// Descendants stops each agent that Name started, directly or through
	// another agent, and keeps Name.
	Descendants bool
	Logger      *slog.Logger
}

// Stopped is the result of one stop of a descendants stop.
type Stopped struct {
	Name    string `json:"name"`
	Pane    string `json:"pane"`
	Outcome string `json:"outcome"`
	Error   any    `json:"error"`
}

// Run closes the pane of the agent and removes its record. It never closes a
// workspace and never removes a worktree, so the other agents of the
// workspace keep running. With Descendants, it stops each descendant of the
// agent instead, each one after the agents that it started.
func Run(ctx context.Context, home string, options Options) output.Envelope {
	logger := agent.Logger(options.Logger)
	if options.Descendants {
		return runDescendants(ctx, home, options.Name, logger)
	}
	// The layout lock keeps a spawn of the name from starting between the
	// close of the pane and the removal of the record.
	var envelope output.Envelope
	var session string
	if err := agent.Hold(home, func() error {
		envelope, session = run(ctx, home, options, logger)
		return nil
	}); err != nil {
		envelope = output.Failed("lock", err.Error())
	}
	logStop(logger, options.Name, envelope, session)
	return envelope
}

// logStop logs the event of one stop with target name.
func logStop(logger *slog.Logger, name string, envelope output.Envelope, session string) {
	attrs := []any{"command", "agent stop", "target", name, "outcome", envelope.Outcome}
	if session != "" {
		attrs = append(attrs, "harness_session_id", session)
	}
	if envelope.Error != nil {
		attrs = append(attrs, "error", fmt.Sprint(envelope.Error))
	}
	logger.Debug("agent stop", attrs...)
}

// load returns the record of name, or a failed envelope.
func load(home, name string) (agent.Record, *output.Envelope) {
	record, err := agent.Load(home, name)
	if errors.Is(err, agent.ErrNotFound) {
		failed := output.Failed("agent", "unknown agent: "+name)
		return record, &failed
	}
	if err != nil {
		failed := output.Failed("agent", err.Error())
		return record, &failed
	}
	return record, nil
}

// run returns the envelope and the harness session ID that pane.get reports,
// or an empty ID.
func run(ctx context.Context, home string, options Options, logger *slog.Logger) (output.Envelope, string) {
	record, failed := load(home, options.Name)
	if failed != nil {
		return *failed, ""
	}
	return stopRecord(ctx, home, record, logger)
}

// runDescendants stops each descendant of name under one hold of the layout
// lock. It tries each one and reports each result.
func runDescendants(ctx context.Context, home, name string, logger *slog.Logger) output.Envelope {
	var envelope output.Envelope
	if err := agent.Hold(home, func() error {
		if _, failed := load(home, name); failed != nil {
			envelope = *failed
			return nil
		}
		records, err := agent.List(home)
		if err != nil {
			envelope = output.Failed("agent", err.Error())
			return nil
		}
		envelope = stopEach(ctx, home, descendants(records, name), logger)
		return nil
	}); err != nil {
		envelope = output.Failed("lock", err.Error())
	}
	return envelope
}

// descendants returns each record whose chain of parents reaches name, each
// one after the records that it started. Siblings keep the order of records.
// A cycle of parents ends the walk, and name is never in the result.
func descendants(records []agent.Record, name string) []agent.Record {
	children := map[string][]agent.Record{}
	for _, record := range records {
		children[record.Parent] = append(children[record.Parent], record)
	}
	seen := map[string]bool{name: true}
	var order []agent.Record
	var walk func(string)
	walk = func(parent string) {
		for _, child := range children[parent] {
			if seen[child.Name] {
				continue
			}
			seen[child.Name] = true
			walk(child.Name)
			order = append(order, child)
		}
	}
	walk(name)
	return order
}

// stopEach stops each record in order and combines the results. The outcome
// is ok when each stop is ok, failed when each stop failed, else partial.
func stopEach(ctx context.Context, home string, records []agent.Record, logger *slog.Logger) output.Envelope {
	effects := []output.Effect{}
	results := []Stopped{}
	var failures []string
	ok, failed := 0, 0
	for _, record := range records {
		envelope, session := stopRecord(ctx, home, record, logger)
		logStop(logger, record.Name, envelope, session)
		effects = append(effects, envelope.Effects...)
		results = append(results, Stopped{Name: record.Name, Pane: record.Pane, Outcome: envelope.Outcome, Error: envelope.Error})
		switch envelope.Outcome {
		case output.OutcomeOK:
			ok++
		case output.OutcomeFailed:
			failed++
		}
		if envelope.Error != nil {
			failures = append(failures, fmt.Sprintf("stop %s: %v", record.Name, envelope.Error))
		}
	}
	switch {
	case ok == len(records):
		return output.Envelope{Outcome: output.OutcomeOK, Phase: "complete", Effects: effects, Error: nil, Result: results}
	case failed == len(records):
		return output.Envelope{Outcome: output.OutcomeFailed, Phase: "stop", Effects: effects, Error: strings.Join(failures, "; "), Result: results}
	default:
		return output.Envelope{Outcome: output.OutcomePartial, Phase: "stop", Effects: effects, Error: strings.Join(failures, "; "), Result: results}
	}
}

// stopRecord closes the pane of record and removes the record. It returns the
// envelope and the harness session ID that pane.get reports, or an empty ID.
func stopRecord(ctx context.Context, home string, record agent.Record, logger *slog.Logger) (output.Envelope, string) {
	effects := []output.Effect{}
	pane, err := herdr.PaneGet(ctx, record.Pane, herdr.WithLogger(logger))
	session := agent.SessionID(pane.AgentSession)
	switch {
	case agent.IsCode(err, herdr.CodePaneNotFound):
		effects = append(effects, output.Effect{Resource: "pane", Path: record.Pane, Action: "gone"})
	case err != nil:
		return output.Failed("pane", fmt.Sprintf("agent %s: %s", record.Name, err)), session
	default:
		if err := herdr.PaneClose(ctx, record.Pane, herdr.WithLogger(logger)); err != nil {
			return output.Failed("close", fmt.Sprintf("close pane %s: %s", record.Pane, err)), session
		}
		effects = append(effects, output.Effect{Resource: "pane", Path: record.Pane, Action: "closed"})
	}

	if err := agent.Remove(home, record.Name); err != nil {
		return output.Envelope{Outcome: output.OutcomePartial, Phase: "record", Effects: effects, Error: "remove record: " + err.Error(), Result: record}, session
	}
	effects = append(effects, output.Effect{Resource: "record", Path: "agents/" + record.Name + ".json", Action: "removed"})
	return output.Envelope{Outcome: output.OutcomeOK, Phase: "complete", Effects: effects, Error: nil, Result: record}, session
}

// Text renders the effects of one stop.
func Text(envelope output.Envelope) string {
	var lines []string
	for _, effect := range envelope.Effects {
		lines = append(lines, fmt.Sprintf("%s %s %s", effect.Action, effect.Resource, effect.Path))
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}
