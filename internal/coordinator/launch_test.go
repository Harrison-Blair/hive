package coordinator

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/lib/ostest"
)

type execCall struct {
	dir, binary string
	args, env   []string
}

// launchOptions runs Run in the root pane of a fake herdr workspace, so no
// test reaches the herdr of the user.
func launchOptions(t *testing.T, home, dir string, pick func(Choice, bool) (Choice, bool, error), calls *[]execCall) Options {
	t.Helper()
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("home", home, false)
	return Options{
		Home: home,
		Dir:  dir,
		Name: Name,
		Pane: pane.ID,
		// No test starts a real CLI.
		Update: func() {},
		Pick:   pick,
		Exec: func(dir, binary string, args, env []string) error {
			*calls = append(*calls, execCall{dir, binary, args, env})
			return nil
		},
		Now:    func() time.Time { return time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC) },
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestRunWritesRecordAndExecsHarness(t *testing.T) {
	cases := []struct {
		choice     Choice
		wantBinary string
		wantArgs   []string
	}{
		{Choice{Harness: "pi", Model: "openai-codex/gpt-6-sol"}, "pi", []string{"--model", "openai-codex/gpt-6-sol", "-e", "<home>/extensions/hive-inbox.ts"}},
		{Choice{Harness: "claude", Model: "claude-opus-5-5"}, "claude", []string{"--dangerously-skip-permissions", "--settings", `{"crossSessionInbound":"accept"}`, "--model", "claude-opus-5-5"}},
		{Choice{Harness: "codex", Model: "gpt-6-sol"}, "codex", []string{"--no-daemon", "--dangerously-bypass-approvals-and-sandbox", "--model", "gpt-6-sol", "-c", "check_for_update_on_startup=false"}},
	}
	for _, tc := range cases {
		t.Run(tc.choice.Harness, func(t *testing.T) {
			home := t.TempDir()
			dir := t.TempDir()
			var calls []execCall
			opts := launchOptions(t, home, dir, func(Choice, bool) (Choice, bool, error) { return tc.choice, true, nil }, &calls)
			if err := Run(opts); err != nil {
				t.Fatal(err)
			}
			record, err := agent.Load(home, "coordinator")
			if err != nil {
				t.Fatal(err)
			}
			want := agent.Record{Name: "coordinator", Pane: opts.Pane, Harness: tc.choice.Harness, Model: tc.choice.Model, Cwd: dir, StartedAt: time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)}
			if record != want {
				t.Fatalf("record = %+v; want %+v", record, want)
			}
			wantArgs := slices.Clone(tc.wantArgs)
			for i, arg := range wantArgs {
				wantArgs[i] = strings.ReplaceAll(arg, "<home>/extensions/hive-inbox.ts", filepath.Join(home, "extensions", "hive-inbox.ts"))
			}
			if len(calls) != 1 || calls[0].dir != dir || calls[0].binary != tc.wantBinary || !slices.Equal(calls[0].args, wantArgs) {
				t.Fatalf("exec calls = %+v; want one %s %v in %s", calls, tc.wantBinary, wantArgs, dir)
			}
			saved, ok, err := LoadChoice(home)
			if err != nil || !ok || saved.Harness != tc.choice.Harness || saved.Model != tc.choice.Model {
				t.Fatalf("saved choice = %+v %v %v; want %+v", saved, ok, err, tc.choice)
			}
		})
	}
}

func TestRunPassesLastChoiceToPicker(t *testing.T) {
	home := t.TempDir()
	last := Choice{Harness: "claude", Model: "claude-sonnet-5-5", Models: map[string]string{"claude": "claude-sonnet-5-5", "codex": "gpt-6.1-sol"}}
	if err := SaveChoice(home, last); err != nil {
		t.Fatal(err)
	}
	var got Choice
	var gotOK bool
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(c Choice, ok bool) (Choice, bool, error) {
		got, gotOK = c, ok
		return Choice{}, false, nil
	}, &calls)
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if !gotOK || got.Harness != last.Harness || got.Model != last.Model || !maps.Equal(got.Models, last.Models) {
		t.Fatalf("picker got %+v %v; want %+v true", got, gotOK, last)
	}
}

func TestRunSavesTheChosenModelAndKeepsTheOtherHarnesses(t *testing.T) {
	home := t.TempDir()
	last := Choice{Harness: "claude", Model: "claude-opus-5-5", Models: map[string]string{"claude": "claude-opus-5-5", "codex": "gpt-6.1-sol", "pi": "old/model"}}
	if err := SaveChoice(home, last); err != nil {
		t.Fatal(err)
	}
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) {
		return Choice{Harness: "pi", Model: "a/b"}, true, nil
	}, &calls)
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	got, ok, err := LoadChoice(home)
	want := map[string]string{"claude": "claude-opus-5-5", "codex": "gpt-6.1-sol", "pi": "a/b"}
	if err != nil || !ok || got.Harness != "pi" || got.Model != "a/b" || !maps.Equal(got.Models, want) {
		t.Fatalf("saved choice = %+v, %v, %v; want pi a/b with models %v", got, ok, err, want)
	}
}

// TestRunSaveKeepsAModelThatAnotherPickerSavedMeanwhile proves that the save
// reads the file again: a second bare hive saved claude while this picker
// was open with the older snapshot.
func TestRunSaveKeepsAModelThatAnotherPickerSavedMeanwhile(t *testing.T) {
	home := t.TempDir()
	if err := SaveChoice(home, Choice{Harness: "codex", Model: "gpt-6-sol", Models: map[string]string{"codex": "gpt-6-sol"}}); err != nil {
		t.Fatal(err)
	}
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) {
		other := Choice{Harness: "claude", Model: "claude-opus-5-5", Models: map[string]string{"codex": "gpt-6-sol", "claude": "claude-opus-5-5"}}
		if err := SaveChoice(home, other); err != nil {
			t.Fatal(err)
		}
		return Choice{Harness: "codex", Model: "gpt-6.1-sol"}, true, nil
	}, &calls)
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	got, _, err := LoadChoice(home)
	want := map[string]string{"claude": "claude-opus-5-5", "codex": "gpt-6.1-sol"}
	if err != nil || got.Harness != "codex" || got.Model != "gpt-6.1-sol" || !maps.Equal(got.Models, want) {
		t.Fatalf("saved choice = %+v, %v; want codex gpt-6.1-sol with models %v", got, err, want)
	}
}

func TestRunQuitWritesNothingAndDoesNotExec(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{}, false, nil }, &calls)
	if err := Run(opts); err != nil {
		t.Fatalf("Run = %v; want nil on quit", err)
	}
	if len(calls) != 0 {
		t.Fatalf("exec calls = %+v; want none", calls)
	}
	if _, err := agent.Load(home, "coordinator"); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("Load = %v; want ErrNotFound", err)
	}
	if _, err := os.Stat(filepath.Join(home, "coordinator-choice.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("choice file stat = %v; want not exist", err)
	}
}

func TestRunReturnsPickerAndExecErrors(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{}, false, errors.New("tty gone") }, &calls)
	if err := Run(opts); err == nil || err.Error() != "picker: tty gone" {
		t.Fatalf("Run = %v; want picker: tty gone", err)
	}
	opts = launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
	opts.Exec = func(string, string, []string, []string) error { return errors.New("no such file") }
	if err := Run(opts); err == nil {
		t.Fatal("Run = nil; want the exec error")
	}
}

func TestRunRejectsUnknownHarness(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "vim", Model: "x"}, true, nil }, &calls)
	if err := Run(opts); err == nil || len(calls) != 0 {
		t.Fatalf("Run = %v, calls %v; want error and no exec", err, calls)
	}
	if _, err := agent.Load(home, "coordinator"); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("Load = %v; want no record", err)
	}
}

func TestRunLabelsItsTabCoordinatorBeforeExec(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
	// This fake replaces the fake of launchOptions as HERDR_SOCKET_PATH.
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("my workspace", home, false)
	opts.Pane = pane.ID
	opts.Exec = func(dir, binary string, args, env []string) error {
		got, _ := fake.Pane(pane.ID)
		if got.TabLabel != "coordinator" {
			t.Errorf("tab label at exec = %q, want coordinator", got.TabLabel)
		}
		calls = append(calls, execCall{dir, binary, args, env})
		return nil
	}
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("exec calls = %+v; want one", calls)
	}
	if ws := fake.Workspaces(); len(ws) != 1 || ws[0].Label != "my workspace" {
		t.Fatalf("workspaces = %+v; want the label unchanged", ws)
	}
}

func TestRunExecsWhenTheTabLabelFails(t *testing.T) {
	for _, method := range []string{"pane.get", "tab.rename"} {
		t.Run(method, func(t *testing.T) {
			home := t.TempDir()
			var calls []execCall
			var logs strings.Builder
			opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
			fake := agenttest.NewHerdr(t)
			_, pane := fake.AddWorkspace("w", home, false)
			fake.Fail(method, "internal_error", "boom")
			opts.Pane = pane.ID
			opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
			if err := Run(opts); err != nil {
				t.Fatal(err)
			}
			if len(calls) != 1 {
				t.Fatalf("exec calls = %+v; want one", calls)
			}
			if got, _ := fake.Pane(pane.ID); got.TabLabel != "" {
				t.Fatalf("tab label = %q; want none", got.TabLabel)
			}
			if !strings.Contains(logs.String(), `"level":"WARN"`) || !strings.Contains(logs.String(), "boom") {
				t.Fatalf("logs = %s; want a WARN event with the error", logs.String())
			}
		})
	}
}

func TestRunWithoutPaneDoesNotLabelATab(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
	fake := agenttest.NewHerdr(t)
	opts.Pane = ""
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("exec calls = %+v; want one", calls)
	}
	if got := len(fake.Requests("pane.get")) + len(fake.Requests("tab.rename")); got != 0 {
		t.Fatalf("herdr calls = %d; want none", got)
	}
}

func TestRunExecsTheHarnessWithTheGuide(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	var logs strings.Builder
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "codex", Model: "gpt-x"}, true, nil }, &calls)
	opts.Guide = "say \"hi\"\nnow"
	opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	want := []string{"--no-daemon", "--dangerously-bypass-approvals-and-sandbox", "--model", "gpt-x", "-c", "check_for_update_on_startup=false", "-c", `developer_instructions="say \"hi\"\nnow"`}
	size := 40
	if runtime.GOOS == "windows" {
		want[len(want)-1], size = `developer_instructions=say 'hi'\nnow`, 36
	}
	if len(calls) != 1 || !slices.Equal(calls[0].args, want) {
		t.Fatalf("exec calls = %+v; want args %q", calls, want)
	}
	if !strings.Contains(logs.String(), fmt.Sprintf(`"<guide %d bytes>"`, size)) || strings.Contains(logs.String(), "say ") {
		t.Fatalf("logs = %s; want the guide placeholder and no guide text", logs.String())
	}
}

func TestRunGivesTheHarnessTheHome(t *testing.T) {
	t.Setenv("HIVE_HOME", "relative-home")
	home := t.TempDir()
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("exec calls = %+v; want one", calls)
	}
	var homes []string
	for _, pair := range calls[0].env {
		if value, ok := strings.CutPrefix(pair, "HIVE_HOME="); ok {
			homes = append(homes, value)
		}
	}
	if !slices.Equal(homes, []string{home}) {
		t.Fatalf("HIVE_HOME values in the harness environment = %q; want only %q", homes, home)
	}
	if !slices.ContainsFunc(calls[0].env, func(pair string) bool { return strings.HasPrefix(pair, "PATH=") }) {
		t.Fatalf("harness environment = %q; want the process environment kept", calls[0].env)
	}
}

// TestRunUsesItsNameEverywhere proves that a project coordinator saves its
// record, labels its tab, logs as itself, and is the caller of its pane under
// one name.
func TestRunUsesItsNameEverywhere(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	var logs strings.Builder
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
	fake := agenttest.NewHerdr(t)
	_, pane := fake.AddWorkspace("w", home, false)
	opts.Pane = pane.ID
	opts.Name = "hive-coordinator"
	opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if record, err := agent.Load(home, "hive-coordinator"); err != nil || record.Pane != pane.ID {
		t.Fatalf("record = %+v, %v; want hive-coordinator in pane %s", record, err, pane.ID)
	}
	if _, err := agent.Load(home, "coordinator"); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("Load(coordinator) = %v; want ErrNotFound", err)
	}
	if got, _ := fake.Pane(pane.ID); got.TabLabel != "hive-coordinator" {
		t.Fatalf("tab label = %q; want hive-coordinator", got.TabLabel)
	}
	if caller, err := agent.CallerName(home, pane.ID); err != nil || caller != "hive-coordinator" {
		t.Fatalf("CallerName = %q, %v; want hive-coordinator", caller, err)
	}
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if !strings.Contains(line, `"agent_id":"hive-coordinator"`) {
			t.Fatalf("log event %s; want agent_id hive-coordinator", line)
		}
	}
}

// TestRunReplacesTheOldCoordinatorRecordOfItsPane proves that a coordinator
// record of an earlier run in the same pane does not keep the pane, with or
// without a worktree, while the record of another agent of the pane stays.
func TestRunReplacesTheOldCoordinatorRecordOfItsPane(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
	opts.Name = "hive-coordinator"
	for _, record := range []agent.Record{
		{Name: "coordinator", Pane: opts.Pane, Harness: "pi", Model: "old"},
		{Name: "web-coordinator", Pane: opts.Pane, Harness: "pi", Model: "old"},
		{Name: "a-2-coordinator", Pane: opts.Pane, Harness: "pi", Model: "old", Worktree: "/wt/a"},
		{Name: "coordinator-3", Pane: opts.Pane, Harness: "pi", Model: "old"},
		{Name: "reviewer", Pane: opts.Pane, Harness: "pi", Model: "old"},
	} {
		if err := agent.Save(home, record); err != nil {
			t.Fatal(err)
		}
	}
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"coordinator", "web-coordinator", "a-2-coordinator", "coordinator-3"} {
		if _, err := agent.Load(home, name); !errors.Is(err, agent.ErrNotFound) {
			t.Errorf("Load(%s) = %v; want the old record of the pane removed", name, err)
		}
	}
	for _, name := range []string{"reviewer"} {
		if _, err := agent.Load(home, name); err != nil {
			t.Errorf("Load(%s) = %v; want the record kept", name, err)
		}
	}
}

// TestRunKeepsAnOldCoordinatorOfAnotherPane proves that the coordinator
// record of another pane stays, so agent stop can still close that pane.
func TestRunKeepsAnOldCoordinatorOfAnotherPane(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
	opts.Name = "hive-coordinator"
	old := agent.Record{Name: "coordinator", Pane: "w9:p9", Harness: "pi", Model: "old"}
	if err := agent.Save(home, old); err != nil {
		t.Fatal(err)
	}
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if got, err := agent.Load(home, "coordinator"); err != nil || got.Pane != old.Pane {
		t.Fatalf("Load(coordinator) = %+v, %v; want the record of pane w9:p9 kept", got, err)
	}
}

// TestRunTakesTheNextNameWhenTheNameIsLiveBeforeThePicker proves that a
// launch whose resolved name another launch takes before Run checks it gets
// the next free name, and does not fail or touch the record of the live
// agent. A record of a pane that is gone gives its name back.
func TestRunTakesTheNextNameWhenTheNameIsLiveBeforeThePicker(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(t.TempDir(), "app")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var calls []execCall
	picked := false
	opts := launchOptions(t, home, dir, func(Choice, bool) (Choice, bool, error) {
		picked = true
		return Choice{Harness: "pi", Model: "a/b"}, true, nil
	}, &calls)
	fake := agenttest.NewHerdr(t)
	ws, mine := fake.AddWorkspace("w", dir, false)
	other := fake.AddPane(ws.ID, dir)
	opts.Pane = mine.ID
	name, err := ResolveName(home, dir, mine.ID, opts.Logger)
	if err != nil || name != "app-coordinator" {
		t.Fatalf("ResolveName = %q, %v; want app-coordinator", name, err)
	}
	opts.Name = name
	live := agent.Record{Name: name, Pane: other.ID, Harness: "claude", Model: "m"}
	if err := agent.Save(home, live); err != nil {
		t.Fatal(err)
	}
	if err := Run(opts); err != nil {
		t.Fatalf("Run = %v; want nil", err)
	}
	if !picked || len(calls) != 1 {
		t.Fatalf("picked %v, exec calls %d; want the picker and one exec", picked, len(calls))
	}
	if got, _ := agent.Load(home, name); got != live {
		t.Fatalf("record %s = %+v; want %+v unchanged", name, got, live)
	}
	if got, err := agent.Load(home, "app-2-coordinator"); err != nil || got.Pane != mine.ID {
		t.Fatalf("record app-2-coordinator = %+v, %v; want pane %s", got, err, mine.ID)
	}
	if got, _ := fake.Pane(mine.ID); got.TabLabel != "app-2-coordinator" {
		t.Fatalf("tab label = %q; want app-2-coordinator", got.TabLabel)
	}

	fake.ClosePane(other.ID)
	if err := Run(opts); err != nil {
		t.Fatalf("Run after the pane closed = %v; want nil", err)
	}
	if got, err := agent.Load(home, name); err != nil || got.Pane != mine.ID {
		t.Fatalf("record = %+v, %v; want pane %s", got, err, mine.ID)
	}
	if _, err := agent.Load(home, "app-2-coordinator"); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("Load(app-2-coordinator) = %v; want the old record of the pane removed", err)
	}
}

// TestRunReplacesItsOwnRecordOnARerun proves that bare hive starts again in
// the pane that holds the record of its name.
func TestRunReplacesItsOwnRecordOnARerun(t *testing.T) {
	home := t.TempDir()
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "new/model"}, true, nil }, &calls)
	opts.Name = "hive-coordinator"
	if err := agent.Save(home, agent.Record{Name: opts.Name, Pane: opts.Pane, Harness: "pi", Model: "old/model"}); err != nil {
		t.Fatal(err)
	}
	if err := Run(opts); err != nil {
		t.Fatalf("Run = %v; want nil", err)
	}
	if got, err := agent.Load(home, opts.Name); err != nil || got.Model != "new/model" || len(calls) != 1 {
		t.Fatalf("record = %+v, %v, exec calls %d; want model new/model and one exec", got, err, len(calls))
	}
}

// TestConcurrentLaunchesInOneDirectoryGetTwoNames proves that two bare hive
// launches in directories of one base name, with both pickers open at the
// same time, save two records with two names, so neither overwrites the
// other.
func TestConcurrentLaunchesInOneDirectoryGetTwoNames(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(t.TempDir(), "app")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := agenttest.NewHerdr(t)
	_, one := fake.AddWorkspace("one", dir, false)
	_, two := fake.AddWorkspace("two", dir, false)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var picking sync.WaitGroup
	picking.Add(2)
	errs := make(chan error, 2)
	for _, pane := range []string{one.ID, two.ID} {
		name, err := ResolveName(home, dir, pane, logger)
		if err != nil || name != "app-coordinator" {
			t.Fatalf("ResolveName = %q, %v; want app-coordinator before both pickers", name, err)
		}
		go func() {
			errs <- Run(Options{
				Home: home, Dir: dir, Name: name, Pane: pane,
				Update: func() {},
				Pick: func(Choice, bool) (Choice, bool, error) {
					picking.Done()
					picking.Wait()
					return Choice{Harness: "pi", Model: "a/b"}, true, nil
				},
				Exec:   func(string, string, []string, []string) error { return nil },
				Now:    time.Now,
				Logger: logger,
			})
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("Run = %v", err)
		}
	}
	records, err := agent.List(home)
	if err != nil {
		t.Fatal(err)
	}
	panes := map[string]string{}
	for _, record := range records {
		panes[record.Name] = record.Pane
	}
	if len(panes) != 2 || panes["app-coordinator"] == "" || panes["app-2-coordinator"] == "" || panes["app-coordinator"] == panes["app-2-coordinator"] {
		t.Fatalf("records = %v; want app-coordinator and app-2-coordinator in two panes", panes)
	}
	for name, pane := range panes {
		if got, _ := fake.Pane(pane); got.TabLabel != name {
			t.Fatalf("tab of pane %s = %q; want %s", pane, got.TabLabel, name)
		}
	}
}

// TestRunGivesTheHarnessTheScratchPlace checks that bare hive makes the
// scratch place of the project of its working directory before the harness
// starts, and sets HIVE_TMP to it in place of an inherited value.
func TestRunGivesTheHarnessTheScratchPlace(t *testing.T) {
	t.Setenv("HIVE_TMP", "/old/scratch")
	home := t.TempDir()
	dir := filepath.Join(t.TempDir(), "Coord Dir")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "tmp", "coord-dir")
	var calls []execCall
	opts := launchOptions(t, home, dir, func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
	exec := opts.Exec
	opts.Exec = func(dir, binary string, args, env []string) error {
		if info, err := os.Stat(want); err != nil || !info.IsDir() {
			t.Errorf("scratch place %s at the harness start: %v; want a directory", want, err)
		}
		return exec(dir, binary, args, env)
	}
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("exec calls = %+v; want one", calls)
	}
	var tmps []string
	for _, pair := range calls[0].env {
		if value, ok := strings.CutPrefix(pair, "HIVE_TMP="); ok {
			tmps = append(tmps, value)
		}
	}
	if !slices.Equal(tmps, []string{want}) {
		t.Fatalf("HIVE_TMP values in the harness environment = %q; want only %q", tmps, want)
	}
}

// TestRunFailsWhenTheScratchPlaceCannotBeMade checks that bare hive returns
// the cause and starts no harness when the tmp directory of the home is a
// file.
func TestRunFailsWhenTheScratchPlaceCannotBeMade(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "tmp"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var calls []execCall
	opts := launchOptions(t, home, t.TempDir(), func(Choice, bool) (Choice, bool, error) { return Choice{Harness: "pi", Model: "a/b"}, true, nil }, &calls)
	if err := Run(opts); err == nil || !strings.Contains(err.Error(), "scratch place") {
		t.Fatalf("Run = %v; want the scratch place error", err)
	}
	if len(calls) != 0 {
		t.Fatalf("exec calls = %+v; want none", calls)
	}
}

// fakeClaudeCLI puts a claude script first on PATH. It replies to the
// initialize request of hive with the rows opus → claude-opus-5-5,
// fable → claude-fable-5-2, and claude-fable-5-2[1m] → claude-fable-5-2, and
// else exits with 3.
func fakeClaudeCLI(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	reply := `{"type":"control_response","response":{"subtype":"success","request_id":"hive-models-1","response":{"models":[` +
		`{"value":"opus","resolvedModel":"claude-opus-5-5"},{"value":"fable","resolvedModel":"claude-fable-5-2"},{"value":"claude-fable-5-2[1m]","resolvedModel":"claude-fable-5-2"}]}}}`
	script := "#!/bin/sh\nIFS= read -r line\n" +
		"case \"$line\" in *'\"request_id\":\"hive-models-1\"'*) ;; *) exit 3 ;; esac\n" +
		"case \"$line\" in *'\"subtype\":\"initialize\"'*) ;; *) exit 3 ;; esac\n" +
		"printf '%s\\n' '" + reply + "'\n" +
		"while IFS= read -r line; do :; done\n"
	if err := ostest.Script(dir, "claude", script); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// C13 and C20: a native Claude reply, through the picker with the saved
// choice claude-fable-5-2 on the second row, to the start of the harness.
func TestRunStartsAModelOfTheNativeClaudeList(t *testing.T) {
	cases := []struct {
		name  string
		downs int
		want  string
	}{
		{"C13 saved choice", 0, "claude-fable-5-2"},
		{"C20 suffixed row", 1, "claude-fable-5-2[1m]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeClaudeCLI(t)
			home := t.TempDir()
			if err := SaveChoice(home, Choice{Harness: "claude", Model: "claude-fable-5-2"}); err != nil {
				t.Fatal(err)
			}
			pick := func(last Choice, hasLast bool) (Choice, bool, error) {
				m := enterAndDiscover(t, NewPicker(last, hasLast, profileModels(slog.New(slog.NewTextHandler(io.Discard, nil)))))
				var rows []string
				for line := range strings.SplitSeq(view(m), "\n") {
					if strings.Contains(line, "claude-fable-5-2") {
						rows = append(rows, line)
					}
				}
				first := lineWith(t, view(m), "claude-opus-5-5")
				if strings.Contains(first, "▸") || strings.Contains(first, "✓ last") {
					t.Fatalf("first row = %q; want no cursor and no mark on claude-opus-5-5\n%s", first, view(m))
				}
				if len(rows) != 2 || !strings.Contains(rows[0], "▸ claude-fable-5-2 ") || !strings.Contains(rows[0], "✓ last") ||
					strings.Contains(rows[1], "▸") || strings.Contains(rows[1], "✓ last") || !strings.Contains(rows[1], "claude-fable-5-2[1m]") {
					t.Fatalf("rows = %q; want the cursor and ✓ last on claude-fable-5-2 only, then claude-fable-5-2[1m]\n%s", rows, view(m))
				}
				for range tc.downs {
					m = update(t, m, press(tea.KeyDown))
				}
				m = update(t, m, press(tea.KeyEnter))
				choice, ok := m.Result()
				return choice, ok, nil
			}
			var calls []execCall
			if err := Run(launchOptions(t, home, t.TempDir(), pick, &calls)); err != nil {
				t.Fatal(err)
			}
			if len(calls) != 1 || calls[0].binary != "claude" {
				t.Fatalf("exec calls = %+v; want one claude", calls)
			}
			var models []string
			for i, arg := range calls[0].args {
				if arg == "--model" && i+1 < len(calls[0].args) {
					models = append(models, calls[0].args[i+1])
				}
			}
			if !slices.Equal(models, []string{tc.want}) {
				t.Fatalf("--model values = %q; want [%s]", models, tc.want)
			}
		})
	}
}

// C14: the saved choice is a typed alias, here fable, which is part of the
// text of two rows. No row of the native Claude list has the mark, and the
// cursor is on the first row.
func TestPickerMarksNoNativeRowForATypedAlias(t *testing.T) {
	fakeClaudeCLI(t)
	last := Choice{Harness: "claude", Model: "fable"}
	m := enterAndDiscover(t, NewPicker(last, true, profileModels(slog.New(slog.NewTextHandler(io.Discard, nil)))))
	screen := view(m)
	if strings.Contains(screen, "✓ last") {
		t.Fatalf("a row has ✓ last; want none:\n%s", screen)
	}
	if line := lineWith(t, screen, "▸"); !strings.Contains(line, "▸ claude-opus-5-5 ") {
		t.Fatalf("cursor line = %q; want the first row claude-opus-5-5", line)
	}
}

// The picker discovery fails with the Lookup error for an unknown harness.
func TestProfileModelsFailsForAnUnknownHarness(t *testing.T) {
	_, err := profileModels(slog.New(slog.NewTextHandler(io.Discard, nil)))("vim")
	if err == nil || !strings.HasPrefix(err.Error(), "unknown harness: vim") {
		t.Fatalf("err = %v; want the unknown harness error", err)
	}
}
