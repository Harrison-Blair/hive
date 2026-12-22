package graph

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/lib/ostest"
)

// Each call runs one fetch from the live model and returns just its logs.
func graphLogs(t *testing.T, dir string) (*agenttest.Herdr, string, agent.Record, func(tea.Msg) string) {
	t.Helper()
	h := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	_, pane := h.AddWorkspace("test", dir, false)
	h.StartAgent(pane.ID, "worker", "codex", "idle")
	h.SetArgs(pane.ID, []string{"private-argument"})
	record := agent.Record{Name: "worker", Pane: pane.ID, Harness: "codex", Cwd: dir, StartedAt: time.Now().Add(-time.Hour)}
	if err := agent.Save(home, record); err != nil {
		t.Fatal(err)
	}
	log := agenttest.NewLog(t)
	m := liveModel(home, log.Logger)
	return h, home, record, func(event tea.Msg) string {
		t.Helper()
		before := len(log.Text())
		var cmd tea.Cmd
		if event == nil {
			cmd = m.Init()().(tea.BatchMsg)[0]
		} else {
			next, commands := m.Update(event)
			m = next.(Model)
			cmd = commands
			if _, tick := event.(clockMsg); tick {
				cmd = commands().(tea.BatchMsg)[1] // skip the clock timer
			}
		}
		m = update(t, m, cmd())
		got := log.Text()[before:]
		if strings.Contains(got, "private-argument") {
			t.Fatal("graph logged a process argument")
		}
		return got
	}
}

func wantLog(t *testing.T, got string, parts ...string) {
	t.Helper()
	if len(parts) == 0 && got != "" {
		t.Fatalf("unchanged automatic refresh logged:\n%s", got)
	}
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in logs:\n%s", part, got)
		}
	}
}

// inJSON returns path as a JSON log line shows it.
func inJSON(t *testing.T, path string) string {
	t.Helper()
	data, err := json.Marshal(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestGraphLogsRefreshes(t *testing.T) {
	dir := repository(t)
	h, home, record, refresh := graphLogs(t, dir)
	tick := clockMsg(clock)
	full := func(got string) {
		t.Helper()
		wantLog(t, got, "herdr request", "herdr reply", "pane.process_info", "agent list", "symbolic-ref")
		if strings.Count(got, `"msg":"agent list"`) != 1 || strings.Count(got, `"msg":"git"`) != 2 {
			t.Fatalf("want one list and two Git events per refresh:\n%s", got)
		}
	}
	initial := refresh(nil)
	full(initial)
	if strings.Contains(initial, "graph refresh") {
		t.Fatalf("initial load reported a change:\n%s", initial)
	}
	h.SetForegroundCwd(record.Pane, t.TempDir()) // pane details outside the graph
	wantLog(t, refresh(tick))
	full(refresh(tea.KeyPressMsg{Code: 'r'}))
	wantLog(t, refresh(clockMsg(clock.Add(time.Second))))
	if n := len(h.Requests("pane.get")); n != 4 {
		t.Fatalf("pane.get calls = %d, want 4", n)
	}
	h.SetStatus(record.Pane, "working")
	got := refresh(tick)
	full(got)
	wantLog(t, got, `"entries_changed":true`, "working")
	wantLog(t, refresh(tick))
	h.SetSession(record.Pane, "fresh-session")
	got = refresh(tick)
	full(got)
	wantLog(t, got, `"entries_changed":true`, "fresh-session")
	record.Model = "another"
	if err := agent.Save(home, record); err != nil {
		t.Fatal(err)
	}
	got = refresh(tick)
	full(got)
	wantLog(t, got, `"entries_changed":true`)
	if err := exec.Command("git", "-C", dir, "branch", "-m", "topic").Run(); err != nil {
		t.Fatal(err)
	}
	got = refresh(tick)
	full(got)
	wantLog(t, got, `"labels_changed":true`)
	wantLog(t, refresh(tick))
}

func TestGraphLogsCheckoutRootChange(t *testing.T) {
	dir := filepath.Join(repository(t), "sub")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, _, refresh := graphLogs(t, dir)
	refresh(nil)
	if err := exec.Command("git", "init", "-b", "main", dir).Run(); err != nil {
		t.Fatal(err)
	}
	wantLog(t, refresh(clockMsg(clock)), "agent list", "symbolic-ref", `"roots_changed":true`)
	wantLog(t, refresh(clockMsg(clock)))
}

func TestGraphLogsFailuresAndRecovery(t *testing.T) {
	h, home, record, refresh := graphLogs(t, repository(t))
	tick := clockMsg(clock)
	refresh(nil)
	for range 2 {
		h.Fail("pane.get", "server_error", "offline")
		got := refresh(tick)
		wantLog(t, got, "herdr request", "herdr reply", "herdr error", "offline", "agent list", "failed")
		if strings.Contains(got, "graph refresh") {
			t.Fatalf("list failure reported a change or recovery:\n%s", got)
		}
		if strings.Index(got, "herdr request") > strings.Index(got, "herdr error") {
			t.Fatalf("error logged before request:\n%s", got)
		}
	}
	wantLog(t, refresh(tick), "agent list", "symbolic-ref", `"recovered":true`)
	wantLog(t, refresh(tick))
	for range 2 {
		h.Fail("pane.process_info", "server_error", "unavailable")
		got := refresh(tick)
		wantLog(t, got, "herdr request", "herdr reply", "herdr error", "pane.process_info", "unavailable", "WARN", "agent record kept")
		if strings.Contains(got, "pane.get") || strings.Contains(got, "symbolic-ref") {
			t.Fatalf("the warning repeated successful probes:\n%s", got)
		}
	}
	wantLog(t, refresh(tick), "agent list", "symbolic-ref", `"recovered":true`)
	wantLog(t, refresh(tick))
	// A stale record can appear and be pruned between two identical snapshots.
	dead := agent.Record{Name: "dead", Pane: record.Pane, Harness: "claude"}
	if err := agent.Save(home, dead); err != nil {
		t.Fatal(err)
	}
	wantLog(t, refresh(tick), "agent record removed", "dead", "no harness process")
}

func TestGraphLogsGitFailures(t *testing.T) {
	dir := t.TempDir()
	_, _, _, refresh := graphLogs(t, dir)
	tick := clockMsg(clock)
	wantLog(t, refresh(nil), "rev-parse", `"exit_code":128`)
	wantLog(t, refresh(tick))
	// A broken worktree link also reports "not a git repository".
	link := filepath.Join(dir, ".git")
	if err := os.WriteFile(link, []byte("gitdir: missing\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		wantLog(t, refresh(tick), "rev-parse", "ERROR", `"error":"exit status 128"`)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	wantLog(t, refresh(tick), "agent list", "rev-parse", `"recovered":true`)
	wantLog(t, refresh(tick))
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		wantLog(t, refresh(tick), "rev-parse", "ERROR", `"error":"exit status 128"`)
	}
	// A Git wrapper can fail without emitting a diagnostic. Exit 1
	// belongs to the detached case only for symbolic-ref.
	bin := t.TempDir()
	if err := ostest.Script(bin, "git", "#!/bin/sh\nexit 1\n"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	wantLog(t, refresh(tick), "rev-parse", "ERROR", `"error":"exit status 1"`)
}

func TestGraphLogsDetachedCheckout(t *testing.T) {
	dir := repository(t)
	if err := exec.Command("git", "-C", dir, "checkout", "--detach").Run(); err != nil {
		t.Fatal(err)
	}
	_, _, _, refresh := graphLogs(t, dir)
	wantLog(t, refresh(nil), "symbolic-ref", "rev-parse", `"exit_code":1`)
	wantLog(t, refresh(clockMsg(clock)))
	wantLog(t, refresh(tea.KeyPressMsg{Code: 'r'}), "symbolic-ref", "rev-parse")
}

func gitWarning(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.fsync")
	t.Setenv("GIT_CONFIG_VALUE_0", "unknown-component,another-unknown")
}

func TestGraphLogsGitWarnings(t *testing.T) {
	dir := repository(t)
	_, _, _, refresh := graphLogs(t, dir)
	refresh(nil)
	gitWarning(t)
	for range 2 {
		wantLog(t, refresh(clockMsg(clock)), "WARN", "rev-parse")
	}
}

func TestGraphLogsBareRepository(t *testing.T) {
	dir := t.TempDir()
	if err := exec.Command("git", "init", "--bare", dir).Run(); err != nil {
		t.Fatal(err)
	}
	_, _, _, refresh := graphLogs(t, dir)
	wantLog(t, refresh(nil), "rev-parse", `"exit_code":128`)
	wantLog(t, refresh(clockMsg(clock)))
}

func TestGraphLogsEmptyListAndRecovery(t *testing.T) {
	_, home, record, refresh := graphLogs(t, t.TempDir())
	file := filepath.Join(home, "agents", record.Name+".json")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	wantLog(t, refresh(nil), "agent list")
	tick := clockMsg(clock)
	wantLog(t, refresh(tick))
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantLog(t, refresh(tick), "agent list", "failed", "read agent record")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	wantLog(t, refresh(tick), "agent list", `"recovered":true`)
	wantLog(t, refresh(tick))
}

// Quitting during a slow checkout can end the program before the fetch
// returns. A deletion and a warning from list must already be logged.
func TestGraphLogsRecordEventsBeforeCheckout(t *testing.T) {
	h := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	_, pane := h.AddWorkspace("test", "", false)
	h.StartAgent(pane.ID, "worker", "codex", "idle")
	log := agenttest.NewLog(t)
	m := liveModel(home, log.Logger)
	m = update(t, m, m.fetch()())
	for _, record := range []agent.Record{
		{Name: "dead", Pane: "w1:p999", Harness: "claude"},
		{Name: "worker", Pane: pane.ID, Harness: "codex", Cwd: t.TempDir()},
	} {
		if err := agent.Save(home, record); err != nil {
			t.Fatal(err)
		}
	}
	h.Fail("pane.process_info", "server_error", "unavailable")
	checkout := m.options.Checkout
	m.options.Checkout = func(ctx context.Context, path string) (string, string) {
		wantLog(t, log.Text(), "agent record removed", "herdr error", "unavailable", "agent record kept")
		return checkout(ctx, path)
	}
	m = update(t, m, m.startFetch(true)())
	if len(m.entries) != 1 {
		t.Fatal("expected one remaining checkout")
	}
}

func TestGraphLogsIndependentRecovery(t *testing.T) {
	h, home, record, refresh := graphLogs(t, repository(t))
	gitWarning(t)
	tick := clockMsg(clock)
	wantLog(t, refresh(nil), "WARN", "rev-parse")
	h.Fail("pane.process_info", "server_error", "unavailable")
	wantLog(t, refresh(tick), "agent record kept", "unavailable")
	wantLog(t, refresh(tick), "pane.get", "pane.process_info", "agent list", "WARN", `"recovered":true`)
	settled := func(got string) {
		t.Helper()
		wantLog(t, got, "WARN")
		if strings.Contains(got, "graph refresh") || strings.Contains(got, `"msg":"agent list"`) {
			t.Fatalf("repeated recovery details:\n%s", got)
		}
	}
	settled(refresh(tick))

	// One agent recovers while another still fails the same check.
	other := h.AddPane("w1", record.Cwd)
	h.StartAgent(other.ID, "second", "codex", "idle")
	record.Name, record.Pane = "second", other.ID
	if err := agent.Save(home, record); err != nil {
		t.Fatal(err)
	}
	refresh(tick)
	h.Fail("pane.process_info", "server_error", "unavailable")
	h.Fail("pane.process_info", "server_error", "unavailable")
	wantLog(t, refresh(tick), "worker", "second")
	h.Fail("pane.process_info", "server_error", "unavailable")
	wantLog(t, refresh(tick), "agent list", "agent record kept", `"recovered":true`)
	h.Fail("pane.process_info", "server_error", "unavailable")
	settled(refresh(tick))
}

func TestGraphLogsGitWarningsWithExpectedExits(t *testing.T) {
	for _, kind := range []string{"detached", "bare", "outside"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			code := `"exit_code":128`
			switch kind {
			case "detached":
				dir = repository(t)
				if err := exec.Command("git", "-C", dir, "checkout", "--detach").Run(); err != nil {
					t.Fatal(err)
				}
				code = `"exit_code":1`
				gitWarning(t)
			case "bare":
				if err := exec.Command("git", "init", "--bare", dir).Run(); err != nil {
					t.Fatal(err)
				}
				gitWarning(t)
			case "outside":
				// Git checks tracing before repository discovery and core.fsync after.
				t.Setenv("GIT_TRACE", "unknown-component")
			}
			_, _, _, refresh := graphLogs(t, dir)
			tick := clockMsg(clock)
			for _, event := range []tea.Msg{nil, tick, tick, tea.KeyPressMsg{Code: 'r'}} {
				got := refresh(event)
				wantLog(t, got, "WARN", code)
				if strings.Contains(got, "ERROR") || strings.Contains(got, "unknown-component") || strings.Contains(got, "graph refresh") {
					t.Fatalf("unexpected Git log:\n%s", got)
				}
			}
		})
	}
}

func TestGraphLogsGitErrorWithWarning(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_TRACE2", "unknown-component")
	// Git versions describe a broken gitfile differently. Start with the
	// link already broken so the repeated probes see the same label.
	link := filepath.Join(dir, ".git")
	if err := os.WriteFile(link, []byte("gitdir: missing\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, _, refresh := graphLogs(t, dir)
	wantLog(t, refresh(nil), "ERROR", "rev-parse")
	tick := clockMsg(clock)
	for range 2 {
		got := refresh(tick)
		wantLog(t, got, "ERROR", "rev-parse")
		if strings.Contains(got, "unknown-component") || strings.Contains(got, "graph refresh") {
			t.Fatalf("unexpected Git failure log:\n%s", got)
		}
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	wantLog(t, refresh(tick), "agent list", "WARN", `"recovered":true`)
}

func TestGraphLogsIndependentGitRecovery(t *testing.T) {
	first, second := repository(t), repository(t)
	h, home, record, refresh := graphLogs(t, first)
	other := h.AddPane("w1", second)
	h.StartAgent(other.ID, "second", "codex", "idle")
	record.Name, record.Pane, record.Cwd = "second", other.ID, second
	if err := agent.Save(home, record); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{first, second} {
		if err := exec.Command("git", "-C", dir, "config", "core.fsync", "unknown-component").Run(); err != nil {
			t.Fatal(err)
		}
	}
	firstLogged, secondLogged := inJSON(t, first), inJSON(t, second)
	wantLog(t, refresh(nil), "WARN", firstLogged, secondLogged)
	if err := exec.Command("git", "-C", first, "config", "--unset", "core.fsync").Run(); err != nil {
		t.Fatal(err)
	}
	tick := clockMsg(clock)
	wantLog(t, refresh(tick), "agent list", "WARN", firstLogged, secondLogged, `"recovered":true`)
	got := refresh(tick)
	wantLog(t, got, "WARN", secondLogged)
	if strings.Contains(got, firstLogged) || strings.Contains(got, "graph refresh") {
		t.Fatalf("repeated Git recovery:\n%s", got)
	}
}

func TestGraphLogsSkippedProbes(t *testing.T) {
	dir := repository(t)
	if err := exec.Command("git", "-C", dir, "checkout", "--detach").Run(); err != nil {
		t.Fatal(err)
	}
	h, home, record, refresh := graphLogs(t, dir)
	gitWarning(t)
	tick := clockMsg(clock)
	wantLog(t, refresh(nil), "WARN", `"exit_code":1`)
	if err := exec.Command("git", "-C", dir, "checkout", "main").Run(); err != nil {
		t.Fatal(err)
	}
	// The detached commit probe stopped running. The other probes still warn.
	checkChange := func(got, field string) {
		t.Helper()
		if !strings.Contains(got, field) || !strings.Contains(got, `"recovered":false`) || !strings.Contains(got, "agent list") {
			t.Errorf("want a change without recovery:\n%s", got)
		}
	}
	got := refresh(tick)
	wantLog(t, got, "WARN", "symbolic-ref")
	checkChange(got, `"labels_changed":true`)
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	got = refresh(tick)
	wantLog(t, got, "ERROR")
	checkChange(got, `"roots_changed":true`)
	if err := os.Rename(moved, dir); err != nil {
		t.Fatal(err)
	}
	wantLog(t, refresh(tick), "WARN", `"recovered":true`)

	// Replacing a record with a young agent skips the process check.
	h.Fail("pane.process_info", "server_error", "unavailable")
	wantLog(t, refresh(tick), "agent record kept")
	record.StartedAt = time.Now()
	if err := agent.Save(home, record); err != nil {
		t.Fatal(err)
	}
	checkChange(refresh(tick), `"entries_changed":true`)
	if err := os.Remove(filepath.Join(home, "agents", record.Name+".json")); err != nil {
		t.Fatal(err)
	}
	checkChange(refresh(tick), `"entries_changed":true`)
	wantLog(t, refresh(tick))
}

func TestGraphLogsGitTracing(t *testing.T) {
	for _, key := range []string{"GIT_TRACE", "GIT_TRACE_REFS", "normalTarget", "perfTarget", "eventTarget"} {
		t.Run(key, func(t *testing.T) {
			if strings.HasPrefix(key, "GIT_") {
				t.Setenv(key, "1")
			} else {
				traceConfig(t, key)
			}
			checkTracedProbes(t)
		})
	}
}

func traceConfig(t *testing.T, key string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(path, []byte("[trace2]\n"+key+" = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", path)
}

func checkTracedProbes(t *testing.T) {
	t.Helper()
	dir := repository(t)
	bare := t.TempDir()
	if err := exec.Command("git", "init", "--bare", bare).Run(); err != nil {
		t.Fatal(err)
	}
	_, home, record, refresh := graphLogs(t, dir)
	tick := clockMsg(clock)
	probe := func(event tea.Msg, code string) {
		t.Helper()
		got := refresh(event)
		wantLog(t, got, "rev-parse", code)
		if strings.Contains(got, "WARN") || strings.Contains(got, "ERROR") {
			t.Errorf("trace became a diagnostic:\n%s", got)
		}
		if got = refresh(tick); got != "" {
			t.Errorf("trace repeated:\n%s", got)
		}
	}
	probe(nil, "symbolic-ref")
	if err := exec.Command("git", "-C", dir, "checkout", "--detach").Run(); err != nil {
		t.Fatal(err)
	}
	probe(tick, `"exit_code":1`)
	for _, path := range []string{bare, t.TempDir()} {
		record.Cwd = path
		if err := agent.Save(home, record); err != nil {
			t.Fatal(err)
		}
		probe(tick, `"exit_code":128`)
	}
	if err := os.WriteFile(filepath.Join(record.Cwd, ".git"), []byte("gitdir: missing\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantLog(t, refresh(tick), "ERROR", "rev-parse")
}

func TestGraphLogsTraceDestinations(t *testing.T) {
	dir := repository(t)
	_, _, _, refresh := graphLogs(t, dir)
	tick := clockMsg(clock)
	refresh(nil)
	for _, key := range []string{"GIT_TRACE", "GIT_TRACE_SETUP", "GIT_TRACE_PERFORMANCE", "GIT_TRACE2", "GIT_TRACE2_EVENT", "GIT_TRACE2_PERF"} {
		t.Setenv(key, "2")
	}
	t.Setenv("GIT_TRACE", "TRUE")
	wantLog(t, refresh(tick))
	// Have Git report the trace setting it received in its own trace file.
	events := filepath.Join(t.TempDir(), "events")
	t.Setenv("GIT_TRACE2_EVENT", events)
	t.Setenv("GIT_TRACE2_ENV_VARS", "GIT_TRACE")
	wantLog(t, refresh(tick))
	if data, err := os.ReadFile(events); err != nil || !strings.Contains(string(data), `"param":"GIT_TRACE","value":"TRUE"`) {
		t.Fatalf("Git did not receive the original trace setting: %v", err)
	}
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	wantLog(t, refresh(tick))
	if data, err := os.ReadFile(trace); err != nil || !strings.Contains(string(data), "symbolic-ref") {
		t.Fatalf("file trace missing: %v", err)
	}
	gitWarning(t)
	wantLog(t, refresh(tick), "WARN", "symbolic-ref")
}

// Git can check alternates on every command. Give only the short HEAD
// lookup a missing alternate so symbolic-ref still reports just a warning.
func TestGraphLogsDiagnosticsAmongTraces(t *testing.T) {
	dir := repository(t)
	if err := exec.Command("git", "-C", dir, "checkout", "--detach").Run(); err != nil {
		t.Fatal(err)
	}
	traceConfig(t, "eventTarget")
	gitWarning(t)
	_, _, _, refresh := graphLogs(t, dir)
	tick := clockMsg(clock)
	refresh(nil)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	const wrapper = `#!/bin/sh
if [ "$3" = rev-parse ] && [ "$4" = --short ]; then
    export GIT_ALTERNATE_OBJECT_DIRECTORIES="$0.private-alternate"
fi
exec "$TEST_GIT" "$@"
`
	if err := ostest.Script(bin, "git", wrapper); err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	t.Setenv("TEST_GIT", git)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	for range 2 {
		got := refresh(tick)
		wantLog(t, got, "WARN", "symbolic-ref", `"exit_code":1`, "ERROR", `"error":"git reported an error"`, `"args":["rev-parse","--short","HEAD"]`)
		if strings.Contains(got, "private-alternate") || strings.Contains(got, "unknown-component") || strings.Contains(got, "graph refresh") {
			t.Fatalf("unexpected diagnostic or snapshot change:\n%s", got)
		}
	}
	t.Setenv("PATH", path)
	got := refresh(tick)
	wantLog(t, got, "WARN", "agent list", `"recovered":true`, `"labels_changed":false`)
	if strings.Contains(got, "ERROR") {
		t.Fatalf("error remained after recovery:\n%s", got)
	}
}
