package harness

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// piRoute is the approved route for the live check. The suffix keeps the
// requested thinking level. Pi normalizes the native DeepSeek level at start.
const piRoute = "opencode-go/deepseek-v4.1-flash"

func TestPiArgs(t *testing.T) {
	profile, err := Lookup("pi")
	if err != nil {
		t.Fatalf("Lookup(pi) error = %v", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(pi) profile = nil")
	}
	if got, want := profile.Kind(), "pi"; got != want {
		t.Fatalf("Kind() = %q; want %q", got, want)
	}
	if got, want := profile.Args("", nil), []string{}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Args empty = %#v; want %#v", got, want)
	}
	if got, want := profile.Args(piRoute+":medium", nil), []string{"--model", piRoute + ":medium"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Args medium = %#v; want %#v", got, want)
	}
	if got, want := profile.Args("anthropic/claude-sonnet-5-5:high", nil), []string{"--model", "anthropic/claude-sonnet-5-5:high"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Args slash suffix = %#v; want %#v", got, want)
	}
	if got, want := profile.Args("m", []string{"--approve", "--one"}), []string{"--model", "m", "--approve", "--one"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Args extra = %#v; want %#v", got, want)
	}
	for _, arg := range profile.Args(piRoute+":medium", nil) {
		if arg == "--provider" {
			t.Fatalf("Args = %#v; must not pass --provider", profile.Args(piRoute+":medium", nil))
		}
	}
}

func TestPiTimeouts(t *testing.T) {
	profile, err := Lookup("pi")
	if err != nil {
		t.Fatalf("Lookup(pi) error = %v", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(pi) profile = nil")
	}
	if err := Check(profile); err != nil {
		t.Fatalf("Check(pi) error = %v", err)
	}
	start := profile.StartTimeout()
	if start <= 3*time.Second {
		t.Fatalf("StartTimeout() = %s; want more than 3s", start)
	}
	if start > 300*time.Second {
		t.Fatalf("StartTimeout() = %s; want at most 300s", start)
	}
	if got, want := profile.ReadyTimeout(), start; got != want {
		t.Fatalf("ReadyTimeout() = %s; want the start timeout %s", got, want)
	}
}

func TestPiProcessNames(t *testing.T) {
	profile, err := Lookup("pi")
	if err != nil {
		t.Fatalf("Lookup(pi) error = %v", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(pi) profile = nil")
	}
	names := map[string]bool{}
	for _, name := range profile.ProcessNames() {
		names[name] = true
	}
	if !names["pi"] {
		t.Fatalf("ProcessNames() = %#v; want pi", profile.ProcessNames())
	}
	for _, generic := range []string{"node", "python", "sh", "bash"} {
		if names[generic] {
			t.Fatalf("ProcessNames() = %#v; must reject %q", profile.ProcessNames(), generic)
		}
	}
}

func TestPiLookup(t *testing.T) {
	profile, err := Lookup("pi")
	if err != nil {
		t.Fatalf("Lookup(pi) error = %v; want nil", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(pi) profile = nil; want a profile")
	}
	if profile.Kind() != "pi" {
		t.Fatalf("Kind() = %q; want pi", profile.Kind())
	}
	found := false
	for _, kind := range KnownKinds() {
		if kind == "pi" {
			found = true
		}
	}
	if !found {
		t.Fatalf("KnownKinds() = %#v; want pi", KnownKinds())
	}
}

func init() {
	// pi-table prints the file of HIVE_FAKE_FILE and a pattern warning on
	// stderr, and exits with the status of HIVE_FAKE_STATUS.
	fakeScenarios["pi-table"] = func(f *fakeCLI) int {
		data, err := os.ReadFile(os.Getenv("HIVE_FAKE_FILE"))
		if err != nil {
			return 98
		}
		fmt.Fprintln(os.Stderr, "Warning: no models match pattern SECRET-WARNING")
		_, _ = f.out.Write(data)
		status, _ := strconv.Atoi(os.Getenv("HIVE_FAKE_STATUS"))
		return status
	}
}

// fakePiList puts a fake pi on PATH that prints the file path.
func fakePiList(t *testing.T, path string, status int) string {
	t.Helper()
	notes := installFake(t, "pi", "pi-table")
	t.Setenv("HIVE_FAKE_FILE", path)
	t.Setenv("HIVE_FAKE_STATUS", strconv.Itoa(status))
	return notes
}

// fakePiText puts a fake pi on PATH that prints text.
func fakePiText(t *testing.T, text string, status int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "table.txt")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return fakePiList(t, path, status)
}

func piModels(t *testing.T, logger *slog.Logger) ([]string, error) {
	t.Helper()
	profile, err := Lookup("pi")
	if err != nil {
		t.Fatal(err)
	}
	return profile.Models(context.Background(), logger)
}

// C1: moved from internal/coordinator/discover_test.go with the expected
// values unchanged.
func TestPiModelsListsProviderSlashModel(t *testing.T) {
	notes := fakePiList(t, filepath.Join("testdata", "pi-list-models.txt"), 0)
	logger, buf := jsonLogger()
	models, err := piModels(t, logger)
	if err != nil {
		t.Fatal(err)
	}
	if got := readNote(t, notes, "argv"); got != "--list-models" {
		t.Fatalf("argv = %q; want --list-models", got)
	}
	if len(models) != 38 {
		t.Fatalf("len = %d; want 38 (39 lines less the header): %v", len(models), models)
	}
	for _, want := range []string{"openai-codex/gpt-6.1-sol", "opencode-go/claude-haiku-5-5", "opencode-go/step-5-preview"} {
		if !slices.Contains(models, want) {
			t.Errorf("models lack %q", want)
		}
	}
	if slices.Contains(models, "provider/model") {
		t.Errorf("models hold the header row")
	}
	events := logEvents(t, buf, "external process")
	if len(events) != 1 || events[0]["binary"] != "pi" || events[0]["rows"] != float64(38) || events[0]["error"] != nil {
		t.Fatalf("events = %v; want one external process event with rows 38", events)
	}
	if strings.Contains(buf.String(), "SECRET-WARNING") {
		t.Fatalf("log holds the stderr of pi: %s", buf)
	}
}

// C1: a header, a one-column line, and a warning on stderr.
func TestPiModelsSkipsTheHeaderAndShortLines(t *testing.T) {
	fakePiText(t, "provider  model\nlonely\nanthropic  claude-x\n", 0)
	models, err := piModels(t, nil)
	if err != nil || !slices.Equal(models, []string{"anthropic/claude-x"}) {
		t.Fatalf("models = %v, err = %v; want [anthropic/claude-x]", models, err)
	}
}

// Moved from internal/coordinator/discover_test.go: an empty list is an error.
func TestPiModelsEmptyListIsAnError(t *testing.T) {
	fakePiText(t, "provider  model\nlonely\n", 0)
	_, err := piModels(t, nil)
	if err == nil || err.Error() != "pi --list-models: no models" {
		t.Fatalf("err = %v; want pi --list-models: no models", err)
	}
}

// C27: pi prints table rows and exits with a status that is not zero.
func TestPiModelsFailsOnAnExitStatusThatIsNotZero(t *testing.T) {
	fakePiText(t, "provider  model\nanthropic  claude-x\n", 1)
	models, err := piModels(t, nil)
	if err == nil || err.Error() != "pi --list-models: exit status 1" {
		t.Fatalf("models = %v, err = %v; want pi --list-models: exit status 1", models, err)
	}
}

func init() {
	fakeScenarios["pi-silent"] = func(*fakeCLI) int {
		time.Sleep(30 * time.Second)
		return 0
	}
}

// C6 for pi: pi never ends.
func TestPiModelsStopsAtTheLimit(t *testing.T) {
	shorten(t, &modelsTimeout, fakeLimit)
	notes := installFake(t, "pi", "pi-silent")
	started := time.Now()
	_, err := piModels(t, nil)
	elapsed := time.Since(started)
	if err == nil || err.Error() != "pi: no model list within "+fakeLimit.String() {
		t.Fatalf("err = %v; want pi: no model list within "+fakeLimit.String(), err)
	}
	if elapsed > fakeLimit+700*time.Millisecond {
		t.Fatalf("elapsed = %s; want at most 700ms more than %s", elapsed, fakeLimit)
	}
	waitGone(t, notes, "pid")
}

func init() {
	fakeScenarios["pi-silent-child"] = func(f *fakeCLI) int {
		f.child()
		time.Sleep(30 * time.Second)
		return 0
	}
}

func init() {
	// pi-fail-child prints a table, starts a child that holds the output, and
	// exits with status 1.
	fakeScenarios["pi-fail-child"] = func(f *fakeCLI) int {
		f.write("provider  model")
		f.write("anthropic  claude-x")
		f.child()
		return 1
	}
}

// Finding 1 of review round 1, in pi: pi exits with status 1 before the limit,
// and its child holds the output past the limit. The exit status stays the
// cause.
func TestPiModelsKeepsTheExitStatusWhenTheOutputPassesTheLimit(t *testing.T) {
	shorten(t, &modelsTimeout, fakeLimit)
	shorten(t, &exitWait, fakeLimit+800*time.Millisecond)
	notes := installFake(t, "pi", "pi-fail-child")
	t.Cleanup(func() { killNote(t, notes, "child") })
	_, err := piModels(t, nil)
	if err == nil || err.Error() != "pi --list-models: exit status 1" {
		t.Fatalf("err = %v; want pi --list-models: exit status 1", err)
	}
}

// C26 for pi: a child of pi holds the output at the limit.
func TestPiModelsEndsAtTheLimitWhenAChildHoldsTheOutput(t *testing.T) {
	shorten(t, &modelsTimeout, fakeLimit)
	shorten(t, &exitWait, 300*time.Millisecond)
	notes := installFake(t, "pi", "pi-silent-child")
	t.Cleanup(func() { killNote(t, notes, "child") })
	started := time.Now()
	_, err := piModels(t, nil)
	elapsed := time.Since(started)
	if err == nil || err.Error() != "pi: no model list within "+fakeLimit.String() {
		t.Fatalf("err = %v; want pi: no model list within "+fakeLimit.String(), err)
	}
	if elapsed > fakeLimit+time.Second {
		t.Fatalf("elapsed = %s; want at most 1s more than %s", elapsed, fakeLimit)
	}
	waitGone(t, notes, "pid")
}
