package graph

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/agent/list"
	"github.com/charmbracelet/x/ansi"
)

func TestFocusDuringRefresh(t *testing.T) {
	h := agenttest.NewHerdr(t)
	_, p := h.AddWorkspace("test", t.TempDir(), false)
	log := agenttest.NewLog(t)
	m := liveModel(agenttest.Home(t), log.Logger)
	entries := fixture()[:2]
	entries[0].Pane = p.ID
	m = update(t, m, fetchedMsg{entries: entries, at: clock})
	f := tea.KeyPressMsg{Code: 'f'}
	if _, cmd := m.Update(f); cmd != nil || strings.Contains(screen(m), "f focus") {
		t.Fatal("hidden selection can focus")
	}
	m = key(t, m, tea.KeyDown)
	for i, k := range []rune{'g', 'g', tea.KeyEnter} {
		m = key(t, m, k)
		if !strings.Contains(screen(m), "f focus") {
			t.Fatalf("no focus hint: %s", screen(m))
		}
		refresh := m.startFetch(true)
		next, cmd := m.Update(f)
		if cmd == nil {
			t.Fatal("no focus command")
		}
		done := make(chan tea.Msg)
		go func() { done <- refresh() }()
		moved := key(t, next.(Model), tea.KeyDown)
		moved = update(t, moved, cmd())
		<-done
		m.fetching = false
		if moved.status() != "" || moved.details != m.details {
			t.Fatalf("focus changed view: %s", screen(moved))
		}
		calls := h.Requests("pane.focus")
		if len(calls) != i+1 || calls[i].Params["pane_id"] != p.ID {
			t.Fatalf("wrong target: %v", calls)
		}
	}
	wantLog(t, log.Text(), "pane.focus", `"target":"api-coordinator"`, `"msg":"agent focus"`)
	h.Fail("pane.focus", "pane_not_found", "pane closed")
	next, cmd := m.Update(f)
	m = update(t, next.(Model), cmd())
	m = update(t, m, fetchedMsg{entries: entries, at: clock})
	if !strings.Contains(screen(m), "focus failed") || !strings.Contains(screen(m), "pane closed") || key(t, m, tea.KeyEscape).status() != "" {
		t.Fatalf("focus error: %s", screen(m))
	}
}

func TestUnavailableFocus(t *testing.T) {
	for _, entries := range [][]list.Entry{nil, fixture()[7:]} {
		m := loaded(t, entries, 80, 24)
		if _, cmd := m.Update(tea.KeyPressMsg{Code: 'f'}); cmd != nil || strings.Contains(screen(m), "f focus") {
			t.Fatal("focus available without live target")
		}
	}
}

func TestCenteredDetails(t *testing.T) {
	for _, m := range []Model{loaded(t, fixture(), 120, 24), listed(t, fixture(), 120, 24)} {
		before := viewLines(m)
		popup := key(t, m, tea.KeyEnter)
		lines := viewLines(popup)
		if !popup.spinning || lines[1] != before[1] || strings.Count(screen(popup), "esc close") != 1 {
			t.Fatal("lost background, animation or close hint")
		}
		for i := 5; i <= 17; i++ {
			line := ansi.Strip(lines[i])
			under := ansi.Strip(before[i])
			if ansi.Cut(line, 0, 24) != ansi.Cut(under, 0, 24) || ansi.Cut(line, 96, 120) != ansi.Cut(under, 96, 120) {
				t.Fatalf("popup changed the background on row %d", i)
			}
			edges := "┃┃"
			switch i {
			case 5:
				edges = "┏┓"
			case 17:
				edges = "┗┛"
			}
			if ansi.Cut(line, 24, 25)+ansi.Cut(line, 95, 96) != edges {
				t.Fatalf("bad popup row %d: %s", i, line)
			}
		}
		if screen(key(t, popup, tea.KeyEnter)) != screen(m) {
			t.Fatal("did not restore graph")
		}
		for _, entries := range [][]list.Entry{nil, fixture()[1:]} {
			if update(t, popup, fetchedMsg{entries: entries, at: clock}).details {
				t.Fatal("removed agent left popup open")
			}
		}
	}
}

func TestDetailsResize(t *testing.T) {
	e := entry(strings.Repeat("a", 64), "", "idle", "pi", strings.Repeat("界", 30), 0)
	m := key(t, loaded(t, []list.Entry{e}, 120, 40), tea.KeyEnter)
	m = update(t, m, tea.WindowSizeMsg{Width: 31, Height: 9})
	lines := viewLines(m)
	for i := 1; i <= 7; i++ {
		line := ansi.Strip(lines[i])
		if ansi.StringWidth(line) > 31 || !strings.Contains("┓┃┛", ansi.Cut(line, 29, 30)) || ansi.StringWidth(line) < 30 {
			t.Fatalf("broken row %d: %s", i, line)
		}
	}
	if !strings.Contains(lines[7], "┛") {
		t.Fatal("no bottom border")
	}
}
