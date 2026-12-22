package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	hivelog "github.com/Harrison-Blair/hive/internal/lib/log"
)

func init() {
	fakeScenarios["update-ok"] = func(f *fakeCLI) int {
		typed, _ := io.ReadAll(os.Stdin)
		f.note("stdin", string(typed))
		f.note("pgid", processGroup())
		f.write("already up to date")
		return 0
	}
	fakeScenarios["update-fails"] = func(f *fakeCLI) int {
		f.write("to stdout")
		fmt.Fprintln(os.Stderr, "to stderr")
		return 7
	}
	fakeScenarios["update-hangs"] = func(f *fakeCLI) int {
		f.write("downloading")
		f.child()
		time.Sleep(30 * time.Second)
		return 0
	}
	fakeScenarios["update-prints"] = func(f *fakeCLI) int {
		size, _ := strconv.Atoi(os.Getenv("HIVE_FAKE_ENV"))
		_, _ = io.WriteString(f.out, strings.Repeat("x", size))
		return 0
	}
}

// C1: an update runs "BINARY update" and gives its output.
func TestUpdateRunsTheUpdateCommand(t *testing.T) {
	notes := installFake(t, "codex", "update-ok")
	logger, buf := jsonLogger()
	output, err := Update(context.Background(), "codex", logger)
	if err != nil || output != "already up to date\n" {
		t.Fatalf("Update = %q, %v; want the output and no error", output, err)
	}
	if got := readNote(t, notes, "argv"); got != "update" {
		t.Fatalf("arguments = %q; want update", got)
	}
	events := logEvents(t, buf, "external process")
	if len(events) != 1 {
		t.Fatalf("events = %v; want one", events)
	}
	event := events[0]
	if event["level"] != "DEBUG" || event["binary"] != "codex" || fmt.Sprint(event["args"]) != "[update]" || event["body"] != output || event["error"] != nil {
		t.Fatalf("event = %v; want DEBUG, codex, [update], the output, and no error", event)
	}
	if _, ok := event["duration_ms"].(float64); !ok {
		t.Fatalf("event = %v; want duration_ms", event)
	}
}

// C2: a failed update gives the cause and the output of both streams.
func TestUpdateFailsWithTheExitStatusAndTheOutput(t *testing.T) {
	installFake(t, "claude", "update-fails")
	logger, buf := jsonLogger()
	output, err := Update(context.Background(), "claude", logger)
	if err == nil || err.Error() != "exit status 7" || output != "to stdout\nto stderr\n" {
		t.Fatalf("Update = %q, %v; want both streams and exit status 7", output, err)
	}
	events := logEvents(t, buf, "external process")
	if len(events) != 1 || events[0]["level"] != "ERROR" || events[0]["error"] != "exit status 7" || events[0]["body"] != output {
		t.Fatalf("events = %v; want one ERROR event with the exit status and the output", events)
	}
}

// C4: the limit ends an update that hangs, also when a child of the update
// command still holds the output open.
func TestUpdateStopsAtTheLimitWhenAChildHoldsTheOutput(t *testing.T) {
	notes := installFake(t, "pi", "update-hangs")
	// The fake needs time to start its child before the limit.
	shorten(t, &updateTimeout, 1500*time.Millisecond)
	logger, buf := jsonLogger()
	started := time.Now()
	output, err := Update(context.Background(), "pi", logger)
	took := time.Since(started)
	defer killNote(t, notes, "child")
	if err == nil || err.Error() != "did not finish within 1.5 s" || output != "downloading\n" {
		t.Fatalf("Update = %q, %v; want the output and the limit as the cause", output, err)
	}
	if took < 1500*time.Millisecond || took > 10*time.Second {
		t.Fatalf("Update took %s; want the limit of 1.5 s and a short wait for the output", took)
	}
	waitGone(t, notes, "pid")
	events := logEvents(t, buf, "external process")
	if len(events) != 1 || events[0]["error"] != "did not finish within 1.5 s" {
		t.Fatalf("events = %v; want one event with the limit", events)
	}
}

// R5: the limit of the plan.
func TestUpdateLimitIsSixtySeconds(t *testing.T) {
	if updateTimeout != 60*time.Second {
		t.Fatalf("updateTimeout = %s; want 60 s", updateTimeout)
	}
}

// R6: an update cannot read what the user types.
func TestUpdateGetsNoInput(t *testing.T) {
	notes := installFake(t, "codex", "update-ok")
	typed, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.WriteString("yes\n"); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	old := os.Stdin
	os.Stdin = typed
	defer func() { os.Stdin = old; _ = typed.Close() }()
	logger, _ := jsonLogger()
	if _, err := Update(context.Background(), "codex", logger); err != nil {
		t.Fatal(err)
	}
	if readNote(t, notes, "argv") != "update" || readNote(t, notes, "stdin") != "" {
		t.Fatalf("the update ran with %q and read %q; want one run with no input", readNote(t, notes, "argv"), readNote(t, notes, "stdin"))
	}
	rest, err := io.ReadAll(typed)
	if err != nil || string(rest) != "yes\n" {
		t.Fatalf("input left for the picker = %q, %v; want yes", rest, err)
	}
}

// Ctrl+C in the terminal signals the process group of hive, so an update in
// that group ends with hive.
func TestUpdateStaysInTheProcessGroupOfHive(t *testing.T) {
	if onWindows {
		t.Skip("a Windows process has no group ID to read")
	}
	notes := installFake(t, "codex", "update-ok")
	logger, _ := jsonLogger()
	if _, err := Update(context.Background(), "codex", logger); err != nil {
		t.Fatal(err)
	}
	if got, want := readNote(t, notes, "pgid"), processGroup(); got != want {
		t.Fatalf("process group of the update = %s; want %s", got, want)
	}
}

// R8: the log keeps at most 4 KiB of the output.
func TestUpdateLogsAtMost4KiBOfTheOutput(t *testing.T) {
	cases := []struct {
		size, want int
		truncated  any
	}{
		{4096, 4096, nil},
		{4097, 4096, true},
	}
	for _, tc := range cases {
		t.Run(strconv.Itoa(tc.size), func(t *testing.T) {
			installFake(t, "codex", "update-prints")
			t.Setenv("HIVE_FAKE_ENV", strconv.Itoa(tc.size))
			home := t.TempDir()
			logger, err := hivelog.Open(home, "cli")
			if err != nil {
				t.Fatal(err)
			}
			output, err := Update(context.Background(), "codex", logger)
			if err != nil || len(output) != tc.size {
				t.Fatalf("Update = %d bytes, %v; want %d bytes", len(output), err, tc.size)
			}
			files, err := filepath.Glob(filepath.Join(home, "logs", "*.jsonl"))
			if err != nil || len(files) != 1 {
				t.Fatalf("log files = %v, %v; want one", files, err)
			}
			data, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			var event map[string]any
			if err := json.Unmarshal(data, &event); err != nil {
				t.Fatalf("log = %s: %v; want one event", data, err)
			}
			body, _ := event["body"].(string)
			if len(body) != tc.want || event["truncated"] != tc.truncated {
				t.Fatalf("body = %d bytes, truncated %v; want %d bytes, truncated %v", len(body), event["truncated"], tc.want, tc.truncated)
			}
		})
	}
}
