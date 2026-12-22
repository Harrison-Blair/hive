package harness

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/internal/lib/ipc"
	"github.com/Harrison-Blair/hive/internal/lib/style"
	"github.com/charmbracelet/x/ansi"
)

// Stand in for Pi's TUI in plain Node. The layout tests use single-cell text.
const fakeTUI = `
export const stripTerminalSequences = s => s.replace(/\x1b\[\d+[mK]/g, "");
export const visibleWidth = s => stripTerminalSequences(s).length;
export function truncateToWidth(s, width, mark) {
	if (width <= 0) return "";
	// Pi resets styles on both sides of an inserted ellipsis.
	return s.length <= width ? s : s.slice(0, width - mark.length) + "\x1b[0m" + mark + "\x1b[0m";
}
export const replaceControlCharacters = s => s.replace(/\p{Cc}+/gu, " ");
export class Text {
	constructor(text, pad, _, style = s => s) { this.text = text; this.pad = pad; this.style = style; }
	render(width) {
		// Split long words into rows before applying Pi's line callback.
		const size = Math.max(1, width - 2 * this.pad);
		const rows = [];
		for (let line of this.text.split("\n")) {
			while (line.length > size) {
				rows.push(line.slice(0, size));
				line = line.slice(size);
			}
			rows.push(line);
		}
		return rows.map(line => this.style(" ".repeat(this.pad) + line));
	}
}
`

// A provider error can match both classifiers. Pi handles overflow first.
const fakeAI = `
export const isContextOverflow = message => message.errorMessage.includes("prompt is too long");
export const isRetryableAssistantError = message => message.errorMessage.includes("server error");
`

// fakePi reports what the extension sends to Pi 1.10. A custom message can
// start an idle run. At turn_end Pi appends the returned entries and honors
// a continuation on success. A failed request ends the low-level loop. Pi
// can still continue at agent_before_settle. Report steering separately
// because restoring input clears both kinds of steering messages.
const fakePi = `
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
const ext = await import(pathToFileURL(process.argv[2]).href);
const handlers = {};
let renderer;
let running = false;
let compacting = false;
let abort = false;
let outcome, omitted;
const emit = (type, fields) => handlers[type]?.({ type, ...fields }, context);
const context = { isIdle: () => !running && !compacting };
const out = (event, text) => console.log(JSON.stringify({ event, text }));
function report(event, message) {
	assert.equal(message.customType, "hive-inbox");
	assert.equal(message.display, true);
	out(event, message.content);
}
function finish() {
	const prior = { type: "custom", customType: "other" };
	const result = emit("turn_end", { entries: [prior], outcome: abort ? "aborted" : "completed" });
	const entries = result?.entries ?? [prior];
	assert.deepEqual(entries[0], prior);
	for (const entry of entries.slice(1)) {
		assert.equal(entry.type, "custom_message");
		report(result.continue ? "continued" : "stored", entry);
	}
	if (result?.continue) {
		assert(entries.length > 1, "continuation without a report");
		return setTimeout(finish, 20);
	}
	if (!abort) {
		const settled = emit("agent_before_settle", { outcome: "completed", entries: [], context: { contextEntries: [] } });
		assert(!settled?.continue, "another continuation without a new report");
	}
	running = false;
	emit("agent_settled", { aborted: abort });
	out("idle", "");
}
ext.default({
	on: (event, handler) => { handlers[event] = handler; },
	registerMessageRenderer: (type, render) => { if (type === "hive-inbox") renderer = render; },
	sendUserMessage: text => out("editable", text),
	sendMessage: (message, options) => {
		if (compacting) return out("rejected", message.content);
		if (running) return out("steer", message.content);
		if (!options?.triggerTurn) return report("stored", message);
		running = true;
		report("started", message);
		setTimeout(() => emit("agent_start"), 20);
		setTimeout(finish, 300);
	},
});
handlers.session_start({}, context);
process.stdin.setEncoding("utf8");
const timers = () => process.getActiveResourcesInfo().filter((name) => name === "Timeout").length;
process.stdin.on("data", (command) => {
	if (command.trim() === "timers") return out("timers", String(timers()));
	if (command.trim() === "abort") { abort = true; return; }
	if (command.trim() === "work") {
		running = true;
		emit("agent_start");
		return out("working", "");
	}
	if (["normal", "edited", "editedError", "failure", "retry", "cleanup", "overflow", "summary", "cancel", "threshold"].includes(command.trim())) {
		const phase = command.trim();
		const overflow = ["overflow", "summary", "cancel"].includes(phase);
		outcome = overflow || ["failure", "retry", "editedError"].includes(phase) ? "error" : "completed";
		omitted = overflow || ["retry", "edited", "editedError"].includes(phase);
		const errorMessage = phase === "editedError" ? "invalid request" : "server error";
		const message = { role: "assistant", errorMessage: overflow ? "prompt is too long; server error" : errorMessage };
		const result = emit("turn_end", { entries: [], outcome, messageEntryId: "last", message });
		for (const entry of result?.entries ?? []) report("appended", entry);
		if (["summary", "cancel", "threshold"].includes(phase)) {
			emit("session_compact_failed", { reason: overflow ? "overflow" : "threshold", aborted: phase !== "summary" });
		}
		abort = phase === "cleanup";
		return out("between", "");
	}
	if (command.trim() === "settle") {
		assert.equal(timers(), 0, "polling during a run");
		if (!abort) {
			// Retry cancellation, overflow recovery and context edits all omit attempts.
			const contextEntries = [
				{ sourceEntry: { id: "earlier" }, messages: [] },
				{ sourceEntry: { id: "last" }, messages: omitted ? [] : [{ role: "assistant" }] },
			];
			const result = emit("agent_before_settle", { outcome, entries: [], context: { contextEntries } });
			if (result?.continue) {
				out("continued", "");
				emit("agent_start");
				return finish();
			}
		}
		running = false;
		emit("agent_settled", { aborted: abort });
		return out("idle", "");
	}
	if (command.startsWith("{")) {
		const { content, width, expanded, key } = JSON.parse(command);
		const keyText = id => { assert.equal(id, "app.tools.expand"); return key; };
		const fg = (color, s) => { assert.equal(color, "dim"); return "\x1b[2m" + s + "\x1b[22m"; };
		const component = renderer({ content }, { expanded, keyText, outputPad: 1 }, { fg });
		return out("render", component.render(width).join("\n"));
	}
	if (command.trim() === "shutdown") {
		emit("session_shutdown");
		setTimeout(() => emit("agent_settled"), 600);
		return setTimeout(() => out("timers", String(timers() - 1)), 1000); // less this timeout
	}
	compacting = true;
	out("compacting", "");
	setTimeout(() => {
		compacting = false;
		if (command.trim() === "cancelManual") emit("session_compact_failed", { reason: "manual", aborted: true });
		else emit("session_compact");
	}, 500);
});
`

// event is one line of fakePi.
type event struct{ Event, Text string }

// runExtension runs hive-inbox.ts under node with fakePi. It returns the
// inbox of the extension, the stdin of fakePi, and the channel of its events.
func runExtension(t *testing.T) (string, io.Writer, <-chan event) {
	t.Helper()
	inbox, stdin, events, _ := runExtensionIn(t, filepath.Join(t.TempDir(), "herdr.sock"), "w1:p1")
	return inbox, stdin, events
}

// runExtensionIn is runExtension in pane of the herdr at socket. The last
// result ends fakePi.
func runExtensionIn(t *testing.T, socket, pane string) (string, io.Writer, <-chan event, func()) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	runtime := filepath.Join(dir, "run")
	extension := filepath.Join(dir, "hive-inbox.ts")
	runner := filepath.Join(dir, "fake-pi.mjs")
	if err := os.WriteFile(extension, inboxExtension, 0o644); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{"pi-tui": fakeTUI, "pi-ai": fakeAI} {
		module := filepath.Join(dir, "node_modules", "@earendil-works", name)
		if err := os.MkdirAll(module, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(module, "package.json"), []byte(`{"type":"module","main":"index.js"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(module, "index.js"), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(runner, []byte(fakePi), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, runner, extension)
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+runtime, "HERDR_SOCKET_PATH="+socket, "HERDR_PANE_ID="+pane)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := sync.OnceFunc(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	t.Cleanup(stop)
	events := make(chan event, 16)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			var e event
			if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
				e.Event = "unreadable output: " + scanner.Text()
			}
			events <- e
		}
		close(events)
	}()
	inbox := filepath.Join(runtime, "hive-pi", strconv.Itoa(cmd.Process.Pid)+".sock")
	if onWindows {
		inbox = piPipe(socket, pane)
	}
	// A loaded Windows runner can take more than 10 s to start Node.
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		conn, err := ipc.Dial(t.Context(), inbox)
		if err == nil {
			_ = conn.Close()
			return inbox, stdin, events, stop
		}
		if time.Now().After(deadline) {
			t.Fatalf("no extension inbox: %v", err)
		}
	}
}

// writeTo writes each part to inbox in its own write, 200 ms apart, and
// waits for the extension to process the end of the connection.
func writeTo(t *testing.T, inbox string, parts ...string) {
	t.Helper()
	conn, err := ipc.Dial(t.Context(), inbox)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	for i, part := range parts {
		if i > 0 {
			time.Sleep(200 * time.Millisecond)
		}
		if _, err := conn.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	socket, ok := conn.(*net.UnixConn)
	if !ok {
		// A pipe has no end of one direction, so there is no reply to wait for.
		_ = conn.Close()
		time.Sleep(200 * time.Millisecond)
		return
	}
	if err := socket.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if err := socket.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, socket); err != nil {
		t.Fatal(err)
	}
}

func nextEvent(t *testing.T, events <-chan event) event {
	t.Helper()
	select {
	case e, ok := <-events:
		if !ok {
			t.Fatal("the extension process ended")
		}
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("the extension sent no message")
	}
	return event{}
}

func wantEvents(t *testing.T, events <-chan event, want ...event) {
	t.Helper()
	for _, e := range want {
		if got := nextEvent(t, events); got != e {
			t.Fatalf("pi event = %+v; want %+v", got, e)
		}
	}
}

// nextText returns the text of the next event, and fails the test unless pi
// accepted it.
func nextText(t *testing.T, events <-chan event) string {
	t.Helper()
	e := nextEvent(t, events)
	if e.Event != "started" && e.Event != "continued" {
		t.Fatalf("pi event = %+v; want an accepted message", e)
	}
	return e.Text
}

// TestPiExtensionKeepsACharacterSplitAcrossWrites writes one line in two
// writes that split the ⬢ marker.
func TestPiExtensionKeepsACharacterSplitAcrossWrites(t *testing.T) {
	socket, _, texts := runExtension(t)
	line := `{"text":"⬢ boss: héllo"}` + "\n"
	// ⬢ takes bytes 9 to 11.
	writeTo(t, socket, line[:10], line[10:])
	if got := nextText(t, texts); got != "⬢ boss: héllo" {
		t.Fatalf("pi got %q; want ⬢ boss: héllo", got)
	}
}

// TestPiExtensionSurvivesBadRecords sends records cut before their newline, a
// line that is not JSON, and a line without text, and checks that the
// extension drops them, keeps running, and still delivers the valid lines.
func TestPiExtensionSurvivesBadRecords(t *testing.T) {
	socket, _, texts := runExtension(t)
	writeTo(t, socket, `{"text":"⬢ boss: cut off`)
	writeTo(t, socket, `{"text":"⬢ boss: no newline"}`)
	writeTo(t, socket, "not json\n", `{"other":1}`+"\n"+`{"text":0}`+"\n", `{"text":"⬢ boss: after"}`+"\n")
	writeTo(t, socket, `{"text":"⬢ boss: next"}`+"\n")
	for _, want := range []string{"⬢ boss: after", "⬢ boss: next"} {
		if got := nextText(t, texts); got != want {
			t.Fatalf("pi got %q; want %q", got, want)
		}
	}
}

// TestPiExtensionSerializesMessagesToAnIdlePi sends three lines at once to an
// idle pi. The first starts a run and the rest arrive at the next boundary.
func TestPiExtensionSerializesMessagesToAnIdlePi(t *testing.T) {
	socket, _, events := runExtension(t)
	writeTo(t, socket, `{"text":"⬢ boss (parent): héllo\nsecond"}`+"\n"+`{"text":"two"}`+"\n"+`{"text":"three"}`+"\n")
	wantEvents(t, events, event{"started", "⬢ boss (parent): héllo\nsecond"},
		event{"continued", "two"}, event{"continued", "three"}, event{"idle", ""})
	writeTo(t, socket, `{"text":"next"}`+"\n"+`{"text":"last"}`+"\n")
	wantEvents(t, events, event{"started", "next"}, event{"continued", "last"}, event{"idle", ""})
}

func TestPiExtensionAbortKeepsEachReportWithoutRestart(t *testing.T) {
	socket, stdin, events := runExtension(t)
	if _, err := io.WriteString(stdin, "abort\n"); err != nil {
		t.Fatal(err)
	}
	writeTo(t, socket, `{"text":"first"}`+"\n"+`{"text":"same"}`+"\n"+`{"text":"same"}`+"\n")
	wantEvents(t, events, event{"started", "first"}, event{"stored", "same"}, event{"stored", "same"}, event{"idle", ""})
}

// A failed request needs a continuation for reports appended at turn_end.
// A later arrival starts a fresh run. Esc prevents both kinds of restart.
func TestPiExtensionAfterTurnEnd(t *testing.T) {
	for _, tc := range []struct {
		name, phase string
		early       bool
		want        []event
	}{
		{"normal", "normal", false, []event{{"started", "late"}, {"idle", ""}}},
		{"edited", "edited", false, []event{{"started", "late"}, {"idle", ""}}},
		{"editedError", "editedError", false, []event{{"started", "late"}, {"idle", ""}}},
		{"cleanup", "cleanup", false, []event{{"stored", "late"}, {"idle", ""}}},
		{"retry", "retry", false, []event{{"stored", "late"}, {"idle", ""}}},
		{"failure", "failure", false, []event{{"started", "late"}, {"idle", ""}}},
		{"failedRequest", "failure", true, []event{{"continued", ""}, {"idle", ""}}},
		{"cancelledRetry", "retry", true, []event{{"idle", ""}}},
		{"noSummary", "overflow", true, []event{{"continued", ""}, {"idle", ""}}},
		{"failedSummary", "summary", true, []event{{"continued", ""}, {"idle", ""}}},
		{"duringSummary", "summary", false, []event{{"started", "late"}, {"idle", ""}}},
		{"cancelledSummary", "cancel", true, []event{{"idle", ""}}},
		{"duringCancelledSummary", "cancel", false, []event{{"stored", "late"}, {"idle", ""}}},
		{"cancelledThreshold", "threshold", false, []event{{"stored", "late"}, {"idle", ""}}},
		{"nextTurn", "threshold normal", false, []event{{"started", "late"}, {"idle", ""}}},
		{"nextFailure", "threshold failure", true, []event{{"continued", ""}, {"idle", ""}}},
		{"nextOverflow", "threshold summary", false, []event{{"started", "late"}, {"idle", ""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket, stdin, events := runExtension(t)
			command := func(s string) {
				t.Helper()
				if _, err := io.WriteString(stdin, s+"\n"); err != nil {
					t.Fatal(err)
				}
			}
			command("work")
			wantEvents(t, events, event{"working", ""})
			// Esc skips a threshold summary between tool turns without a new agent_start.
			phase, skipped := strings.CutPrefix(tc.phase, "threshold ")
			if skipped {
				command("threshold")
				wantEvents(t, events, event{"between", ""})
			}
			if tc.early {
				writeTo(t, socket, `{"text":"⬢ build: first\n\tone\n\t\ttwo"}`+"\n")
			}
			command(phase)
			if tc.early {
				wantEvents(t, events, event{"appended", "⬢ build: first\n\tone\n\t\ttwo"})
			}
			wantEvents(t, events, event{"between", ""})
			if !tc.early {
				writeTo(t, socket, `{"text":"late"}`+"\n")
			}
			command("settle")
			wantEvents(t, events, tc.want...)
		})
	}
}

func TestPiExtensionPreview(t *testing.T) {
	_, stdin, events := runExtension(t)
	const report = "⬢ build: Tests passed.\n42 checks passed on Linux."
	for _, tc := range []struct {
		content  string
		width    int
		expanded bool
		key      string
		want     string
	}{
		{report, 58, false, "ctrl+o", " ⬢ build: Tests passed. … (ctrl+o to expand)"},
		{report, 58, true, "ctrl+o", " ⬢ build: Tests passed.\n 42 checks passed on Linux."},
		{"⬢ a: ok", 9, false, "alt+x", " ⬢ a: ok"},
		{"⬢ a: ok!", 9, false, "alt+x", " ⬢ a: o…"},
		{"⬢ a: \nnext", 48, false, "alt+x", " ⬢ a: … (alt+x to expand)"},
		{"⬢ a: x\ny", 48, false, "", " ⬢ a: x …"},
		{"⬢ a: x\ny", 27, false, "ctrl+o", " ⬢ a: … (ctrl+o to expand)"},
		{"⬢ a: x\ny", 26, false, "ctrl+o", " ⬢ a: x …"},
		{"⬢ a: x\ny", 1, false, "ctrl+o", "…"},
		{"⬢ boss (parent): ok\ny", 32, false, "ctrl+o", " ⬢ boss (parent): ok …"},
		{"⬢ a: \x1b[31mred\x1b[0m\ax", 48, false, "ctrl+o", " ⬢ a: red x"},
		{"⬢ a: x\t\ty\az", 48, false, "ctrl+o", " ⬢ a: x      y z"},
		{"⬢ a: x\n\tif ok {\n\t\treturn\n\t}", 48, true, "ctrl+o", " ⬢ a: x\n    if ok {\n       return\n    }"},
	} {
		if err := json.NewEncoder(stdin).Encode(map[string]any{
			"content": tc.content, "width": tc.width, "expanded": tc.expanded, "key": tc.key,
		}); err != nil {
			t.Fatal(err)
		}
		got := nextEvent(t, events)
		got.Text = ansi.Strip(got.Text)
		if got != (event{"render", tc.want}) {
			t.Errorf("%q at %d columns, expanded=%v: got %q, want %q", tc.content, tc.width, tc.expanded, got.Text, tc.want)
		}
	}
}

// Check whole raw rows: stripping escapes would hide both stray resets and erase commands.
func TestPiExtensionReportColor(t *testing.T) {
	_, stdin, events := runExtension(t)
	amber := func(s string) string { return "\x1b[" + style.Accent + "m" + s + "\x1b[39m" }
	const progress = "⬢ build: 25%\r\x1b[2K100%"
	for _, tc := range []struct {
		content  string
		width    int
		expanded bool
		want     string
	}{
		{"⬢ boss (parent): ok", 58, false, " " + amber("⬢ boss (parent): ok")},
		{"⬢ build: Tests passed.\nnext", 58, false, " " + amber("⬢ build: Tests passed. …") + "\x1b[2m (ctrl+o to expand)\x1b[22m"},
		{"⬢ a: ok!", 9, false, " " + amber("⬢ a: o…")},
		{"⬢ a: ok!", 1, false, amber("…")},
		{"⬢ a: ok\n1234567890", 9, true, amber(" ⬢ a: ok") + "\n" + amber(" 1234567") + "\n" + amber(" 890")},
		{"⬢ a: \x1b[31mred\x1b[0m\ax", 58, false, " " + amber("⬢ a: red x")},
		{progress, 58, false, " " + amber("⬢ build: 25% 100%")},
		{progress, 58, true, amber(" ⬢ build: 25% 100%")},
	} {
		if err := json.NewEncoder(stdin).Encode(map[string]any{
			"content": tc.content, "width": tc.width, "expanded": tc.expanded, "key": "ctrl+o",
		}); err != nil {
			t.Fatal(err)
		}
		if got := nextEvent(t, events); got != (event{"render", tc.want}) {
			t.Errorf("%q at %d columns, expanded=%v: got %q, want %q", tc.content, tc.width, tc.expanded, got.Text, tc.want)
		}
	}
}

// TestPiExtensionHoldsMessagesDuringCompaction sends a line while pi runs a
// manual compaction, which rejects every message, and checks that the
// extension delivers it after the compaction.
func TestPiExtensionHoldsMessagesDuringCompaction(t *testing.T) {
	for _, command := range []string{"compact", "cancelManual"} {
		socket, stdin, events := runExtension(t)
		if _, err := io.WriteString(stdin, command+"\n"); err != nil {
			t.Fatal(err)
		}
		wantEvents(t, events, event{"compacting", ""})
		writeTo(t, socket, `{"text":"held"}`+"\n")
		wantEvents(t, events, event{"started", "held"})
	}
}

// TestPiExtensionStopsAtShutdown sends two lines during a compaction, checks
// that the extension keeps one timer, and ends the session before the
// compaction ends. The extension must then send nothing and keep no timer.
func TestPiExtensionStopsAtShutdown(t *testing.T) {
	socket, stdin, events := runExtension(t)
	if _, err := io.WriteString(stdin, "compact\n"); err != nil {
		t.Fatal(err)
	}
	if got := nextEvent(t, events); got.Event != "compacting" {
		t.Fatalf("pi event = %+v; want compacting", got)
	}
	writeTo(t, socket, `{"text":"one"}`+"\n")
	writeTo(t, socket, `{"text":"two"}`+"\n")
	if _, err := io.WriteString(stdin, "timers\n"); err != nil {
		t.Fatal(err)
	}
	// One timer of the compaction of fakePi and one of the extension.
	if got, want := nextEvent(t, events), (event{"timers", "2"}); got != want {
		t.Fatalf("pi event = %+v; want %+v", got, want)
	}
	if _, err := io.WriteString(stdin, "shutdown\n"); err != nil {
		t.Fatal(err)
	}
	if got, want := nextEvent(t, events), (event{"timers", "0"}); got != want {
		t.Fatalf("pi event = %+v; want %+v and no message after the shutdown", got, want)
	}
	if _, err := ipc.Dial(t.Context(), socket); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("inbox after shutdown: %v; want not found", err)
	}
}

// Two panes of one herdr have two inboxes, and each gets only its own report.
func TestPiExtensionOfEachPaneHasItsOwnInbox(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "herdr.sock")
	one, _, oneEvents, _ := runExtensionIn(t, socket, "w1:p1")
	two, _, twoEvents, _ := runExtensionIn(t, socket, "w1:p2")
	writeTo(t, one, `{"text":"to one"}`+"\n")
	writeTo(t, two, `{"text":"to two"}`+"\n")
	wantEvents(t, oneEvents, event{"started", "to one"}, event{"idle", ""})
	wantEvents(t, twoEvents, event{"started", "to two"}, event{"idle", ""})
}

// On Windows a pi that starts again in its pane can start before the old one
// releases the pipe. It takes the pipe when it is free.
func TestPiExtensionTakesThePipeOfAnEndedPi(t *testing.T) {
	if !onWindows {
		t.Skip("a Unix socket has the PID of its pi in its name")
	}
	socket := filepath.Join(t.TempDir(), "herdr.sock")
	inbox, _, _, stop := runExtensionIn(t, socket, "w1:p1")
	_, _, events, _ := runExtensionIn(t, socket, "w1:p1")
	time.Sleep(500 * time.Millisecond)
	stop()
	time.Sleep(time.Second)
	writeTo(t, inbox, `{"text":"hi"}`+"\n")
	wantEvents(t, events, event{"started", "hi"})
}
