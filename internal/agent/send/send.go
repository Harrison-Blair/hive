// Package send sends one message to one agent, or to each agent of a list, by
// name.
package send

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/lib/harness"
	"github.com/Harrison-Blair/hive/internal/lib/herdr"
	hivelog "github.com/Harrison-Blair/hive/internal/lib/log"
	"github.com/Harrison-Blair/hive/internal/lib/output"
)

const (
	// waitTimeout bounds the wait of --wait for the end of the turn.
	waitTimeout = 60 * time.Minute
	// startTimeout bounds the wait of --wait for the start of the turn.
	startTimeout = 15 * time.Second
)

// Options holds the values of one send.
type Options struct {
	Name string
	Text string
	Wait bool
	// CallerPane is the HERDR_PANE_ID of the caller.
	CallerPane string
	Logger     *slog.Logger
}

// Result is the target and its status after the send.
type Result struct {
	Name string `json:"name"`
	Pane string `json:"pane"`
	// Sender is the record name of the caller with no parent mark, or
	// "unregistered" for a caller pane with no record.
	Sender string `json:"sender"`
	Status string `json:"status"`
}

// Entry is the result of one delivery of a list send.
type Entry struct {
	Name    string `json:"name"`
	Pane    string `json:"pane"`
	Sender  string `json:"sender"`
	Status  string `json:"status"`
	Outcome string `json:"outcome"`
	// Error is the message of a failed delivery, or nil.
	Error any `json:"error"`
}

// RunList checks the text and the record of each name, and sends nothing when
// a check fails. Then it runs one send for each name, in the order of names,
// with options.Name ignored. Each send gets the label of its own target. The
// outcome is ok when each send is ok, failed when each fails, and partial
// otherwise. The result is one Entry for each name.
func RunList(ctx context.Context, home string, names []string, options Options) output.Envelope {
	logger := agent.Logger(options.Logger)
	if strings.TrimSpace(options.Text) == "" {
		return output.Failed("validate", "TEXT is empty")
	}
	records := make([]agent.Record, 0, len(names))
	for _, name := range names {
		record, err := agent.Load(home, name)
		if errors.Is(err, agent.ErrNotFound) {
			return output.Failed("agent", "unknown agent: "+name)
		}
		if err != nil {
			return output.Failed("agent", err.Error())
		}
		records = append(records, record)
	}
	sender, err := agent.CallerName(home, options.CallerPane)
	if err != nil {
		return output.Failed("caller", err.Error())
	}
	if sender == "" {
		sender = "unregistered"
	}
	entries := make([]Entry, 0, len(records))
	effects := []output.Effect{}
	var failures []string
	for _, record := range records {
		one := options
		one.Name = record.Name
		one.Logger = logger.With("target", record.Name)
		envelope := Run(ctx, home, one)
		entry := Entry{Name: record.Name, Pane: record.Pane, Sender: sender, Outcome: envelope.Outcome, Error: envelope.Error}
		if result, ok := envelope.Result.(Result); ok {
			entry.Status = result.Status
		}
		if envelope.Error != nil {
			failures = append(failures, fmt.Sprint(envelope.Error))
		}
		entries = append(entries, entry)
		effects = append(effects, envelope.Effects...)
	}
	switch len(failures) {
	case 0:
		return output.Envelope{Outcome: output.OutcomeOK, Phase: "complete", Effects: effects, Error: nil, Result: entries}
	case len(entries):
		return output.Envelope{Outcome: output.OutcomeFailed, Phase: "deliver", Effects: effects, Error: strings.Join(failures, "; "), Result: entries}
	default:
		return output.Envelope{Outcome: output.OutcomePartial, Phase: "deliver", Effects: effects, Error: strings.Join(failures, "; "), Result: entries}
	}
}

// Run delivers "⬢ SENDER: TEXT" to the agent of the record Name through the
// native message path of its harness. It never types into the pane. SENDER
// is the record name of the caller pane, with " (parent)" after it when that
// name is the Parent of the target record. A caller pane with no record gives
// the SENDER "unregistered".
func Run(ctx context.Context, home string, options Options) output.Envelope {
	logger := agent.Logger(options.Logger)
	envelope := run(ctx, home, options, logger)
	attrs := []any{"command", "agent send", "target", options.Name, "outcome", envelope.Outcome}
	if envelope.Error != nil {
		attrs = append(attrs, "error", fmt.Sprint(envelope.Error))
	}
	logger.Debug("agent send", attrs...)
	return envelope
}

func run(ctx context.Context, home string, options Options, logger *slog.Logger) output.Envelope {
	if strings.TrimSpace(options.Text) == "" {
		return output.Failed("validate", "TEXT is empty")
	}
	record, err := agent.Load(home, options.Name)
	if errors.Is(err, agent.ErrNotFound) {
		return output.Failed("agent", "unknown agent: "+options.Name)
	}
	if err != nil {
		return output.Failed("agent", err.Error())
	}
	sender, err := agent.CallerName(home, options.CallerPane)
	if err != nil {
		return output.Failed("caller", err.Error())
	}
	// A caller with no record has an empty name, and a target can have an
	// empty Parent. Those two empty values are not a parent relation, so the
	// empty name comes first.
	label := sender
	switch sender {
	case "":
		sender = "unregistered"
		label = sender
	case record.Parent:
		label = sender + " (parent)"
	}
	pane, err := herdr.PaneGet(ctx, record.Pane, herdr.WithLogger(logger))
	if err != nil {
		if agent.IsCode(err, herdr.CodePaneNotFound) {
			return output.Failed("agent", fmt.Sprintf("agent %s is gone: herdr has no pane %s", record.Name, record.Pane))
		}
		return output.Failed("agent", fmt.Sprintf("agent %s: %s", record.Name, err))
	}
	profile, err := harness.Lookup(record.Harness)
	if err != nil {
		return output.Failed("agent", fmt.Sprintf("agent %s: %s", record.Name, err))
	}

	text := "⬢ " + label + ": " + options.Text
	if err := profile.Deliver(ctx, record.Pane, sender, text, logger); err != nil {
		return output.Failed("deliver", fmt.Sprintf("agent %s in pane %s: %s", record.Name, record.Pane, err))
	}
	logger.Debug("agent messaged", "command", "agent send", "target", record.Name, "pane_id", record.Pane, hivelog.Body(text))
	result := Result{Name: record.Name, Pane: record.Pane, Sender: sender, Status: pane.AgentStatus}
	effects := []output.Effect{{Resource: "agent", Path: record.Pane, Action: "messaged"}}
	if !options.Wait {
		return output.Envelope{Outcome: output.OutcomeOK, Phase: "complete", Effects: effects, Error: nil, Result: result}
	}
	partial := func(message string) output.Envelope {
		return output.Envelope{Outcome: output.OutcomePartial, Phase: "wait", Effects: effects, Error: message, Result: result}
	}
	where := fmt.Sprintf("agent %s in pane %s", record.Name, record.Pane)
	if pane.AgentStatus != "working" && pane.AgentStatus != "blocked" {
		started, err := waitStart(ctx, record.Pane, logger)
		if err != nil {
			return partial(fmt.Sprintf("wait for %s: %s", where, err))
		}
		if !started {
			return partial(fmt.Sprintf("%s did not start a turn within %s: hive cannot tell whether it took the message", where, startTimeout))
		}
	}
	info, err := herdr.AgentWait(ctx, herdr.AgentWaitParams{Target: record.Pane, Until: []string{"idle", "done", "blocked"}, TimeoutMS: uint64(waitTimeout / time.Millisecond)}, herdr.WithLogger(logger), herdr.WithDeadline(waitTimeout+10*time.Second))
	if err != nil {
		return partial(fmt.Sprintf("wait for %s: %s", where, err))
	}
	result.Status = info.AgentStatus
	if info.AgentStatus == "blocked" {
		return partial(fmt.Sprintf("agent %s is blocked by a dialog in pane %s: the message waits until the dialog closes; answer it in the pane", record.Name, record.Pane))
	}
	if pane.AgentStatus == "working" {
		// The harness queued the message behind the running turn. That turn
		// can end before a later turn handles the message.
		return partial(fmt.Sprintf("%s was busy when the message arrived: its turn ended with status %s, but hive cannot tell whether that turn handled the message", where, info.AgentStatus))
	}
	return output.Envelope{Outcome: output.OutcomeOK, Phase: "complete", Effects: effects, Error: nil, Result: result}
}

// waitStart waits up to startTimeout for the agent in pane to start the turn
// of the message. agent.wait matches a status that the agent already has, so
// without this wait the old idle or done status could count as the end of the
// turn. It returns false when no turn started.
func waitStart(ctx context.Context, paneID string, logger *slog.Logger) (bool, error) {
	_, err := herdr.AgentWait(ctx, herdr.AgentWaitParams{Target: paneID, Until: []string{"working"}, TimeoutMS: uint64(startTimeout / time.Millisecond)}, herdr.WithLogger(logger), herdr.WithDeadline(startTimeout+10*time.Second))
	if agent.IsCode(err, "timeout") {
		return false, nil
	}
	return err == nil, err
}

// Text renders the result of one send, or one line for each ok delivery of a
// list send.
func Text(envelope output.Envelope) string {
	if entries, ok := envelope.Result.([]Entry); ok {
		var text strings.Builder
		for _, entry := range entries {
			if entry.Outcome == output.OutcomeOK {
				fmt.Fprintf(&text, "sent to %s (%s): %s\n", entry.Name, entry.Pane, entry.Status)
			}
		}
		return text.String()
	}
	result, ok := envelope.Result.(Result)
	if !ok || envelope.Outcome != output.OutcomeOK {
		return ""
	}
	return fmt.Sprintf("sent to %s (%s): %s\n", result.Name, result.Pane, result.Status)
}
