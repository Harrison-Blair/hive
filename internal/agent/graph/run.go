package graph

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/list"
	"github.com/Harrison-Blair/hive/internal/lib/herdr"
	"github.com/Harrison-Blair/hive/internal/lib/output"
)

// Run shows the graph on in and out until the user quits. Each refresh reads
// the entries with the agent list operation.
func Run(home string, logger *slog.Logger, in io.Reader, out io.Writer) error {
	model := liveModel(home, logger)
	_, err := tea.NewProgram(model, tea.WithInput(in), tea.WithOutput(out)).Run()
	return err
}

func liveModel(home string, logger *slog.Logger) Model {
	// Focus can run during a refresh. Only the fetch uses the refresh buffer.
	actions := agent.Logger(logger)
	focus := func(ctx context.Context, e list.Entry) error {
		log := actions.With("target", e.Name, "pane", e.Pane)
		_, err := herdr.PaneFocus(ctx, e.Pane, herdr.WithLogger(log))
		if err != nil {
			log.Error("agent focus", "outcome", output.OutcomeFailed, "error", err)
			return err
		}
		log.Debug("agent focus", "outcome", output.OutcomeOK)
		return nil
	}
	events := &refreshLog{Handler: actions.Handler()}
	logger = slog.New(events)
	fetch := func(ctx context.Context) ([]list.Entry, error) {
		envelope := list.Run(ctx, home, list.Options{Logger: logger})
		if envelope.Outcome != output.OutcomeOK {
			return nil, fmt.Errorf("%s: %v", envelope.Phase, envelope.Error)
		}
		entries, ok := envelope.Result.([]list.Entry)
		if !ok {
			return nil, errors.New("agent list returned no entries")
		}
		return entries, nil
	}
	model := New(Options{Fetch: fetch, Focus: focus, Now: time.Now, Checkout: func(ctx context.Context, dir string) (string, string) {
		return checkout(ctx, dir, logger)
	}})
	model.log = events
	return model
}

// refreshLog belongs to one graph. Only one fetch runs at a time. Hold the
// routine events of a clock tick until the snapshot is known.
type refreshLog struct {
	slog.Handler
	automatic          bool
	pending            []slog.Record
	problems, previous map[probe]slog.Level
	recovered          bool
}

// Identify a probe across refreshes without its changing request ID or error text.
type probe struct {
	event, target, operation string
}

func (l *refreshLog) observe(p probe, level slog.Level) {
	if old, ok := l.previous[p]; ok && level < old {
		l.recovered = true
	}
	if level >= slog.LevelWarn {
		if l.problems == nil {
			l.problems = make(map[probe]slog.Level)
		}
		l.problems[p] = level
	}
}

func (l *refreshLog) Handle(ctx context.Context, r slog.Record) error {
	switch r.Message {
	case "git":
		l.observe(probe{"git", logField(r, "cwd"), logField(r, "args")}, r.Level)
	case "agent record kept", "agent record removed":
		// List warns without a removal reason when the process check fails.
		l.observe(probe{logField(r, "reason"), logField(r, "target"), logField(r, "pane")}, r.Level)
	}
	if l.automatic && r.Level == slog.LevelDebug {
		switch r.Message {
		case "herdr request", "herdr reply", "agent list", "git":
			l.pending = append(l.pending, r.Clone())
			return nil
		case "herdr error":
			// Calls are serial. Send the failed call's request and any
			// reply with its error, even if the snapshot stays the same.
			id := logField(r, "request_id")
			first := len(l.pending)
			for first > 0 && logField(l.pending[first-1], "request_id") == id {
				first--
			}
			for _, event := range l.pending[first:] {
				_ = l.Handler.Handle(ctx, event)
			}
			l.pending = l.pending[:first]
		}
	}
	return l.Handler.Handle(ctx, r)
}

func logField(r slog.Record, key string) string {
	var value string
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			value = a.Value.String()
			return false
		}
		return true
	})
	return value
}

func (l *refreshLog) finish(ctx context.Context, before Model, after fetchedMsg) {
	entries := !slices.Equal(before.entries, after.entries)
	labels := !maps.Equal(before.checkouts, after.checkouts)
	roots := !maps.Equal(before.tops, after.tops)
	changed := before.loaded && after.err == nil && (entries || labels || roots)
	// List retains the same live record without a warning after a successful
	// process check. A young replacement or a missing agent skipped that check.
	if len(l.previous) > 0 {
		for _, e := range after.entries {
			p := probe{"", e.Name, e.Pane}
			_, same := before.states[stateKey{e.Name, e.StartedAt.UnixNano()}]
			if _, warned := l.problems[p]; same && e.Status != "gone" && !warned {
				l.observe(p, slog.LevelDebug)
			}
		}
	}
	recovered := after.err == nil && (before.err != "" || l.recovered)
	if after.err != nil || changed || recovered {
		for _, r := range l.pending {
			_ = l.Handler.Handle(ctx, r)
		}
	}
	if changed || recovered {
		slog.New(l.Handler).Debug("graph refresh", "entries_changed", entries,
			"labels_changed", labels, "roots_changed", roots, "recovered", recovered)
	}
	l.pending = nil
	l.previous, l.problems, l.recovered = l.problems, nil, false
}
