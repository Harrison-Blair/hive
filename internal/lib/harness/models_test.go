package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// echoTalk sends {"id":"t-1"} and returns the field rows of the message with
// that id.
func echoTalk(ex *exchange) ([]string, error) {
	if err := ex.send(map[string]string{"id": "t-1"}); err != nil {
		return nil, err
	}
	raw, err := ex.await(func(raw json.RawMessage) bool {
		var reply struct{ ID string }
		return json.Unmarshal(raw, &reply) == nil && reply.ID == "t-1"
	})
	if err != nil {
		return nil, err
	}
	var reply struct{ Rows []string }
	if err := json.Unmarshal(raw, &reply); err != nil {
		return nil, err
	}
	return reply.Rows, nil
}

func init() {
	// echo replies to the request t-1 with two rows, then exits at the end of
	// its input.
	fakeScenarios["echo"] = func(f *fakeCLI) int {
		if request := f.read(); request == nil || request["id"] != "t-1" {
			return 3
		}
		f.write(`{"id":"t-1","rows":["a","b"]}`)
		f.waitEOF()
		return 0
	}
	// long replies with one line of more than 65,536 bytes.
	fakeScenarios["long"] = func(f *fakeCLI) int {
		f.read()
		f.write(`{"id":"t-1","pad":"` + strings.Repeat("x", 200_000) + `","rows":["long"]}`)
		f.waitEOF()
		return 0
	}
	// silent reads the request and never replies.
	fakeScenarios["silent"] = func(f *fakeCLI) int {
		f.read()
		time.Sleep(30 * time.Second)
		return 0
	}
	// silent-child starts a child that holds the output, then never replies.
	fakeScenarios["silent-child"] = func(f *fakeCLI) int {
		f.child()
		f.read()
		time.Sleep(30 * time.Second)
		return 0
	}
	// quit exits after the request, before a reply.
	fakeScenarios["quit"] = func(f *fakeCLI) int {
		f.read()
		return 0
	}
	// garbage replies with a line that is not JSON.
	fakeScenarios["garbage"] = func(f *fakeCLI) int {
		f.read()
		f.write(`not json SECRET-LINE`)
		f.waitEOF()
		return 0
	}
	// others sends a notification and a reply with another id first.
	fakeScenarios["others"] = func(f *fakeCLI) int {
		f.read()
		f.write(`{"method":"note"}`)
		f.write(`{"id":"t-0","rows":["wrong"]}`)
		f.write(`{"id":"t-1","rows":["right"]}`)
		f.waitEOF()
		return 0
	}
	// stay replies and never exits, also after the end of its input.
	fakeScenarios["stay"] = func(f *fakeCLI) int {
		f.read()
		f.write(`{"id":"t-1","rows":["a"]}`)
		time.Sleep(30 * time.Second)
		return 0
	}
	// slow-exit replies, and exits 300 ms after the end of its input. It notes
	// that it reached its own exit.
	fakeScenarios["slow-exit"] = func(f *fakeCLI) int {
		f.read()
		f.write(`{"id":"t-1","rows":["a"]}`)
		f.waitEOF()
		time.Sleep(300 * time.Millisecond)
		f.note("clean", "yes")
		return 0
	}
	// child-holds starts a child that holds the output, replies, and exits at
	// the end of its input.
	fakeScenarios["child-holds"] = func(f *fakeCLI) int {
		f.child()
		f.read()
		f.write(`{"id":"t-1","rows":["a"]}`)
		f.waitEOF()
		return 0
	}
	// reply-fail replies, then exits with status 1 at the end of its input.
	fakeScenarios["reply-fail"] = func(f *fakeCLI) int {
		f.read()
		f.write(`{"id":"t-1","rows":["a"]}`)
		f.waitEOF()
		return 1
	}
}

func TestDiscoverReturnsTheRowsOfTheReply(t *testing.T) {
	notes := installFake(t, "fake", "echo")
	t.Setenv("HIVE_FAKE_ENV", "kept")
	logger, buf := jsonLogger()
	rows, err := discover(context.Background(), logger, "fake", []string{"--x", ""}, echoTalk)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rows, []string{"a", "b"}) {
		t.Fatalf("rows = %v; want [a b]", rows)
	}
	if got := readNote(t, notes, "argv"); got != "--x\x00" {
		t.Fatalf("argv = %q; want --x and an empty argument", got)
	}
	events := logEvents(t, buf, "external process")
	if len(events) != 1 || events[0]["binary"] != "fake" || events[0]["rows"] != float64(2) || events[0]["level"] != "DEBUG" || events[0]["error"] != nil {
		t.Fatalf("events = %v; want one external process event with rows 2", events)
	}
	if _, ok := events[0]["duration_ms"]; !ok {
		t.Fatalf("event = %v; want duration_ms", events[0])
	}
}

// R12: the CLI gets the environment and the working directory of hive.
func TestDiscoverKeepsTheEnvironmentAndDirectory(t *testing.T) {
	notes := installFake(t, "fake", "echo")
	t.Setenv("HIVE_FAKE_ENV", "kept-value")
	dir := t.TempDir()
	t.Chdir(dir)
	if _, err := discover(context.Background(), nil, "fake", nil, echoTalk); err != nil {
		t.Fatal(err)
	}
	if got := readNote(t, notes, "env"); got != "kept-value" {
		t.Fatalf("env = %q; want kept-value", got)
	}
	if got := readNote(t, notes, "cwd"); got != dir {
		t.Fatalf("cwd = %q; want %q", got, dir)
	}
}

// C21: a reply line longer than 65,536 bytes.
func TestDiscoverReadsALongReplyLine(t *testing.T) {
	installFake(t, "fake", "long")
	rows, err := discover(context.Background(), nil, "fake", nil, echoTalk)
	if err != nil || !slices.Equal(rows, []string{"long"}) {
		t.Fatalf("rows = %v, err = %v; want [long]", rows, err)
	}
}

// C6: the CLI never replies.
func TestDiscoverStopsASilentCLIAtTheLimit(t *testing.T) {
	shorten(t, &modelsTimeout, 200*time.Millisecond)
	notes := installFake(t, "fake", "silent")
	logger, buf := jsonLogger()
	started := time.Now()
	rows, err := discover(context.Background(), logger, "fake", nil, echoTalk)
	elapsed := time.Since(started)
	if err == nil || err.Error() != "fake: no model list within 200ms" {
		t.Fatalf("rows = %v, err = %v; want the limit error", rows, err)
	}
	if elapsed < 200*time.Millisecond || elapsed > 900*time.Millisecond {
		t.Fatalf("elapsed = %s; want 200ms to 900ms", elapsed)
	}
	waitGone(t, notes, "pid")
	events := logEvents(t, buf, "external process")
	if len(events) != 1 || events[0]["level"] != "ERROR" || events[0]["error"] != "fake: no model list within 200ms" || events[0]["rows"] != float64(0) {
		t.Fatalf("events = %v; want one error event", events)
	}
}

// C26 at the limit: a child holds the output of a silent CLI.
func TestDiscoverEndsAtTheLimitWhenAChildHoldsTheOutput(t *testing.T) {
	shorten(t, &modelsTimeout, 200*time.Millisecond)
	notes := installFake(t, "fake", "silent-child")
	t.Cleanup(func() { killNote(t, notes, "child") })
	started := time.Now()
	_, err := discover(context.Background(), nil, "fake", nil, echoTalk)
	elapsed := time.Since(started)
	if err == nil || err.Error() != "fake: no model list within 200ms" {
		t.Fatalf("err = %v; want the limit error", err)
	}
	if elapsed > 900*time.Millisecond {
		t.Fatalf("elapsed = %s; want at most 900ms", elapsed)
	}
	waitGone(t, notes, "pid")
}

// C12: the CLI exits before the reply, or sends a line that is not JSON.
func TestDiscoverFailsOnAnEarlyExitOrInvalidJSON(t *testing.T) {
	for scenario, want := range map[string]string{
		"quit":    "fake: exited before the reply",
		"garbage": "fake: the reply is not valid JSON",
	} {
		t.Run(scenario, func(t *testing.T) {
			installFake(t, "fake", scenario)
			logger, buf := jsonLogger()
			rows, err := discover(context.Background(), logger, "fake", nil, echoTalk)
			if err == nil || err.Error() != want {
				t.Fatalf("rows = %v, err = %v; want %q", rows, err, want)
			}
			if strings.Contains(buf.String(), "SECRET-LINE") {
				t.Fatalf("log holds the reply line: %s", buf)
			}
		})
	}
}

// C4: the CLI is not on PATH.
func TestDiscoverFailsWhenTheCLIIsMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := discover(context.Background(), nil, "fake", nil, echoTalk)
	if err == nil || err.Error() != `fake: exec: "fake": executable file not found in $PATH` {
		t.Fatalf("err = %v; want the not found error", err)
	}
}

// R7, C11: a notification and a reply with another id come first.
func TestDiscoverIgnoresOtherMessages(t *testing.T) {
	installFake(t, "fake", "others")
	rows, err := discover(context.Background(), nil, "fake", nil, echoTalk)
	if err != nil || !slices.Equal(rows, []string{"right"}) {
		t.Fatalf("rows = %v, err = %v; want [right]", rows, err)
	}
}

// C22: the CLI sends the reply and does not exit.
func TestDiscoverStopsACLIThatStaysAfterTheReply(t *testing.T) {
	notes := installFake(t, "fake", "stay")
	started := time.Now()
	rows, err := discover(context.Background(), nil, "fake", nil, echoTalk)
	elapsed := time.Since(started)
	if err != nil || !slices.Equal(rows, []string{"a"}) {
		t.Fatalf("rows = %v, err = %v; want [a]", rows, err)
	}
	if elapsed < time.Second || elapsed > 1800*time.Millisecond {
		t.Fatalf("elapsed = %s; want 1s to 1.8s", elapsed)
	}
	waitGone(t, notes, "pid")
}

// R10: hive waits for the exit of the CLI after the end of its input.
func TestDiscoverWaitsForTheExitAfterTheReply(t *testing.T) {
	notes := installFake(t, "fake", "slow-exit")
	rows, err := discover(context.Background(), nil, "fake", nil, echoTalk)
	if err != nil || !slices.Equal(rows, []string{"a"}) {
		t.Fatalf("rows = %v, err = %v; want [a]", rows, err)
	}
	if readNote(t, notes, "clean") != "yes" {
		t.Fatal("the fake did not reach its own exit; want hive to wait for it")
	}
}

// C26: a child process of the CLI keeps the output open after the stop.
func TestDiscoverEndsWhenAChildHoldsTheOutput(t *testing.T) {
	notes := installFake(t, "fake", "child-holds")
	t.Cleanup(func() { killNote(t, notes, "child") })
	started := time.Now()
	rows, err := discover(context.Background(), nil, "fake", nil, echoTalk)
	elapsed := time.Since(started)
	if err != nil || !slices.Equal(rows, []string{"a"}) {
		t.Fatalf("rows = %v, err = %v; want [a]", rows, err)
	}
	if elapsed > 1800*time.Millisecond {
		t.Fatalf("elapsed = %s; want at most 1.8s", elapsed)
	}
	waitGone(t, notes, "pid")
	// hive closes its end of the output pipe that the child still holds.
	pipe, err := os.Readlink("/proc/" + readNote(t, notes, "child") + "/fd/1")
	if err != nil {
		t.Fatalf("output of the child: %v", err)
	}
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if target, err := os.Readlink("/proc/self/fd/" + entry.Name()); err == nil && target == pipe {
			t.Fatalf("hive still holds the output %s of the CLI as file %s", pipe, entry.Name())
		}
	}
}

// A complete reply is the result, also when the CLI exits with an error after
// it.
func TestDiscoverKeepsACompleteReplyAfterAFailedExit(t *testing.T) {
	installFake(t, "fake", "reply-fail")
	rows, err := discover(context.Background(), nil, "fake", nil, echoTalk)
	if err != nil || !slices.Equal(rows, []string{"a"}) {
		t.Fatalf("rows = %v, err = %v; want [a]", rows, err)
	}
}

// The error of talk becomes the cause with the binary name.
func TestDiscoverNamesTheBinaryInTheCause(t *testing.T) {
	installFake(t, "fake", "echo")
	_, err := discover(context.Background(), nil, "fake", nil, func(*exchange) ([]string, error) {
		return nil, errors.New("boom")
	})
	if err == nil || err.Error() != "fake: boom" {
		t.Fatalf("err = %v; want fake: boom", err)
	}
}

func TestModelLimitsAreTheValuesOfThePlan(t *testing.T) {
	if modelsTimeout != 10*time.Second || exitWait != time.Second {
		t.Fatalf("limits = %s, %s; want 10s, 1s", modelsTimeout, exitWait)
	}
}

// C4: the CLI of the selected harness is not on PATH.
func TestModelsFailWhenTheCLIIsMissing(t *testing.T) {
	for kind, want := range map[string]string{
		"claude": `claude: exec: "claude": executable file not found in $PATH`,
		"codex":  `codex: exec: "codex": executable file not found in $PATH`,
		"pi":     `pi --list-models: exec: "pi": executable file not found in $PATH`,
	} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			profile, err := Lookup(kind)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := profile.Models(context.Background(), nil); err == nil || err.Error() != want {
				t.Fatalf("err = %v; want %q", err, want)
			}
		})
	}
}

// G6: the reply comes before the limit, and the exit wait runs past it. The
// list stays the result.
func TestDiscoverKeepsAReplyWhenTheExitWaitPassesTheLimit(t *testing.T) {
	shorten(t, &modelsTimeout, 300*time.Millisecond)
	notes := installFake(t, "fake", "stay")
	rows, err := discover(context.Background(), nil, "fake", nil, echoTalk)
	if err != nil || !slices.Equal(rows, []string{"a"}) {
		t.Fatalf("rows = %v, err = %v; want [a]", rows, err)
	}
	waitGone(t, notes, "pid")
}
