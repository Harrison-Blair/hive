package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMain runs the test binary as a fake CLI when HIVE_FAKE_CLI names a
// scenario. A fake CLI script on PATH execs the test binary, so each fake can
// read and check the requests of hive in Go.
func TestMain(m *testing.M) {
	if name := os.Getenv("HIVE_FAKE_CLI"); name != "" {
		os.Exit(runFake(name))
	}
	os.Exit(m.Run())
}

// fakeCLI is the side of a fake CLI process: its input, its output, and the
// directory where it writes notes for the test.
type fakeCLI struct {
	in  *json.Decoder
	out io.Writer
	dir string
}

// fakeScenarios holds each fake CLI behavior by name. It returns the exit
// status of the fake.
var fakeScenarios = map[string]func(f *fakeCLI) int{}

func runFake(name string) int {
	f := &fakeCLI{in: json.NewDecoder(bufio.NewReader(os.Stdin)), out: os.Stdout, dir: os.Getenv("HIVE_FAKE_DIR")}
	cwd, _ := os.Getwd()
	f.note("pid", strconv.Itoa(os.Getpid()))
	f.note("argv", strings.Join(os.Args[1:], "\x00"))
	f.note("cwd", cwd)
	f.note("env", os.Getenv("HIVE_FAKE_ENV"))
	f.note("claude_config", os.Getenv("CLAUDE_CONFIG_DIR"))
	scenario, ok := fakeScenarios[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "no fake scenario %q\n", name)
		return 99
	}
	return scenario(f)
}

// note writes value to the file name in the directory of the fake.
func (f *fakeCLI) note(name, value string) {
	if f.dir == "" {
		return
	}
	_ = os.WriteFile(filepath.Join(f.dir, name), []byte(value), 0o644)
}

// read returns the next request of hive, or nil at the end of the input.
func (f *fakeCLI) read() map[string]any {
	var request map[string]any
	if err := f.in.Decode(&request); err != nil {
		return nil
	}
	return request
}

// write prints one line.
func (f *fakeCLI) write(line string) { _, _ = fmt.Fprintln(f.out, line) }

// waitEOF blocks until hive closes the input of the fake. With
// HIVE_FAKE_STAY set, the fake then stays for 30 s.
func (f *fakeCLI) waitEOF() {
	for f.read() != nil {
	}
	if os.Getenv("HIVE_FAKE_STAY") != "" {
		time.Sleep(30 * time.Second)
	}
}

// child starts the test binary as a fake that sleeps, with the output of the
// fake, so it holds the output open. It notes the child PID.
func (f *fakeCLI) child() {
	self, err := os.Executable()
	if err != nil {
		panic(err)
	}
	cmd := exec.Command(self)
	cmd.Env = append(os.Environ(), "HIVE_FAKE_CLI=sleep", "HIVE_FAKE_DIR=")
	cmd.Stdout = os.Stdout
	if err := cmd.Start(); err != nil {
		panic(err)
	}
	f.note("child", strconv.Itoa(cmd.Process.Pid))
}

func init() {
	fakeScenarios["sleep"] = func(*fakeCLI) int {
		time.Sleep(30 * time.Second)
		return 0
	}
}

// installFake puts a script named binary in a new directory, sets PATH to
// that directory alone, and makes the script run scenario. It returns the
// directory of the notes of the fake.
func installFake(t *testing.T, binary, scenario string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	notes := t.TempDir()
	script := "#!/bin/sh\nexec '" + self + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, binary), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HIVE_FAKE_CLI", scenario)
	t.Setenv("HIVE_FAKE_DIR", notes)
	// The race runtime of the test binary sleeps 1 s before an exit.
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	return notes
}

// readNote returns a note of the fake, or "" when the fake did not write it.
func readNote(t *testing.T, notes, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(notes, name))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// waitGone fails the test when the process of the note pid is still running
// after 2 s. A zombie counts as gone: it runs no code and holds no pipe.
func waitGone(t *testing.T, notes, name string) {
	t.Helper()
	pid := readNote(t, notes, name)
	if pid == "" {
		t.Fatalf("the fake wrote no %s note", name)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		stat, err := os.ReadFile("/proc/" + pid + "/stat")
		if os.IsNotExist(err) {
			return
		}
		if err == nil {
			// The state follows the ") " that ends the command name.
			if i := bytes.LastIndex(stat, []byte(") ")); i >= 0 && len(stat) > i+2 && stat[i+2] == 'Z' {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("process %s (%s) still runs", pid, name)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// killNote kills the process of the note pid of name, so no child of a fake
// stays after the test.
func killNote(t *testing.T, notes, name string) {
	t.Helper()
	pid, err := strconv.Atoi(readNote(t, notes, name))
	if err != nil {
		t.Errorf("the fake wrote no %s note", name)
		return
	}
	if process, err := os.FindProcess(pid); err == nil {
		_ = process.Kill()
	}
}

// shorten sets *limit to value for the test.
func shorten(t *testing.T, limit *time.Duration, value time.Duration) {
	t.Helper()
	old := *limit
	*limit = value
	t.Cleanup(func() { *limit = old })
}

// jsonLogger returns a logger that writes JSON lines to the returned buffer.
func jsonLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})), &buf
}

// logEvents returns the log events with message msg.
func logEvents(t *testing.T, buf *bytes.Buffer, msg string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if event["msg"] == msg {
			events = append(events, event)
		}
	}
	return events
}
