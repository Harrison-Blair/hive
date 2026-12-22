package harness

import (
	"context"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestClaudeBypassPermissions(t *testing.T) {
	profile, err := Lookup("claude")
	if err != nil {
		t.Fatal(err)
	}
	args := profile.Args("", nil)
	if len(args) == 0 || args[0] != "--dangerously-skip-permissions" {
		t.Fatalf("Args() = %#v; want --dangerously-skip-permissions", args)
	}
}

func TestClaudeArgsAndTimeouts(t *testing.T) {
	profile, err := Lookup("claude")
	if err != nil {
		t.Fatalf("Lookup(claude) error = %v", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(claude) profile = nil")
	}
	if got, want := profile.Kind(), "claude"; got != want {
		t.Fatalf("Kind() = %q; want %q", got, want)
	}
	const inbound = `{"crossSessionInbound":"accept"}`
	if got, want := profile.Args("", nil), []string{"--dangerously-skip-permissions", "--settings", inbound}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Args empty = %#v; want %#v", got, want)
	}
	if got, want := profile.Args("claude-haiku-5-5", nil), []string{"--dangerously-skip-permissions", "--settings", inbound, "--model", "claude-haiku-5-5"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Args model = %#v; want %#v", got, want)
	}
	if got, want := profile.Args("m", []string{"--one", "--two"}), []string{"--dangerously-skip-permissions", "--settings", inbound, "--model", "m", "--one", "--two"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Args extra = %#v; want %#v", got, want)
	}
	if got, want := profile.StartTimeout(), 120*time.Second; got != want {
		t.Fatalf("StartTimeout() = %s; want %s", got, want)
	}
	if got, want := profile.ReadyTimeout(), 120*time.Second; got != want {
		t.Fatalf("ReadyTimeout() = %s; want %s", got, want)
	}
	if got, want := profile.ProcessNames(), []string{"claude"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ProcessNames() = %#v; want %#v", got, want)
	}
}

func TestProcessNamesRejectGenericNames(t *testing.T) {
	profile, err := Lookup("claude")
	if err != nil {
		t.Fatalf("Lookup(claude) error = %v", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(claude) profile = nil")
	}
	names := map[string]bool{}
	for _, name := range profile.ProcessNames() {
		names[name] = true
	}
	if !names["claude"] {
		t.Fatalf("ProcessNames() = %#v; want claude", profile.ProcessNames())
	}
	for _, generic := range []string{"node", "python", "sh", "bash"} {
		if names[generic] {
			t.Fatalf("ProcessNames() = %#v; must reject %q", profile.ProcessNames(), generic)
		}
	}
}

func init() {
	// claude-init reads one initialize control request. When it is correct,
	// it prints each line of HIVE_FAKE_LINES with {{ID}} replaced by its
	// request ID, and exits at the end of its input. Else it exits with 3 and
	// no reply.
	fakeScenarios["claude-init"] = func(f *fakeCLI) int {
		request := f.read()
		inner, _ := request["request"].(map[string]any)
		id, _ := request["request_id"].(string)
		if request["type"] != "control_request" || id == "" || inner["subtype"] != "initialize" || len(request) != 3 || len(inner) != 1 {
			return 3
		}
		for line := range strings.SplitSeq(os.Getenv("HIVE_FAKE_LINES"), "\n") {
			f.write(strings.ReplaceAll(line, "{{ID}}", id))
		}
		f.waitEOF()
		return 0
	}
}

// claudeRow is one entry of the models field of a Claude reply. An empty
// resolved leaves the field resolvedModel out.
type claudeRow struct{ value, resolved string }

// claudeSuccess is a success control response with rows and account data
// that holds the marker SECRET-ACCOUNT.
func claudeSuccess(rows ...claudeRow) string {
	var models []string
	for _, row := range rows {
		entry := `{"value":` + strconv.Quote(row.value)
		if row.resolved != "" {
			entry += `,"resolvedModel":` + strconv.Quote(row.resolved)
		}
		models = append(models, entry+`,"displayName":"SECRET-NAME","description":"SECRET-DESC"}`)
	}
	return `{"type":"control_response","response":{"subtype":"success","request_id":"{{ID}}","response":{"models":[` + strings.Join(models, ",") +
		`],"account":{"email":"SECRET-ACCOUNT@example.com","organization":"SECRET-ACCOUNT-ORG","subscriptionType":"SECRET-ACCOUNT-SUB"}}}}`
}

// fakeClaude puts a fake claude on PATH that prints lines after a correct
// initialize request.
func fakeClaude(t *testing.T, lines ...string) string {
	t.Helper()
	notes := installFake(t, "claude", "claude-init")
	t.Setenv("HIVE_FAKE_LINES", strings.Join(lines, "\n"))
	return notes
}

func claudeModels(t *testing.T, logger *slog.Logger) ([]string, error) {
	t.Helper()
	profile, err := Lookup("claude")
	if err != nil {
		t.Fatal(err)
	}
	return profile.Models(context.Background(), logger)
}

// C5 and C15: claude alone on PATH, started with the arguments of R1, and the
// rows of the probe of 2026-12-06.
func TestClaudeModelsListsTheRowsOfTheAccount(t *testing.T) {
	notes := fakeClaude(t, claudeSuccess(
		claudeRow{"default", "claude-opus-5-5"},
		claudeRow{"opus", "claude-opus-5-5"},
		claudeRow{"fable", "claude-fable-5-2"},
		claudeRow{"sonnet", "claude-sonnet-5-5"},
		claudeRow{"haiku", "claude-haiku-5-5"},
		claudeRow{"claude-fable-5-1", "claude-fable-5-1"},
		claudeRow{"claude-haiku-4-5-20251001", "claude-haiku-4-5-20251001"},
		claudeRow{"claude-sonnet-5", "claude-sonnet-5"},
		claudeRow{"claude-opus-5", "claude-opus-5"},
		claudeRow{"claude-fable-5", "claude-fable-5"},
		claudeRow{"claude-opus-4-8", "claude-opus-4-8"},
		claudeRow{"claude-opus-4-7", "claude-opus-4-7"},
		claudeRow{"claude-opus-4-6", "claude-opus-4-6"},
		claudeRow{"claude-sonnet-4-6", "claude-sonnet-4-6"},
	))
	models, err := claudeModels(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"claude-opus-5-5", "claude-fable-5-2", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-1",
		"claude-haiku-4-5-20251001", "claude-sonnet-5", "claude-opus-5", "claude-fable-5", "claude-opus-4-8",
		"claude-opus-4-7", "claude-opus-4-6", "claude-sonnet-4-6"}
	if !slices.Equal(models, want) {
		t.Fatalf("models = %v; want %v", models, want)
	}
	wantArgs := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--no-session-persistence", "--tools", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--setting-sources", ""}
	if got := readNote(t, notes, "argv"); got != strings.Join(wantArgs, "\x00") {
		t.Fatalf("argv = %q; want %q", strings.Split(got, "\x00"), wantArgs)
	}
}

// R2 and R3, cases C13, C16 to C19, C23, and C24.
func TestClaudeModelsRowText(t *testing.T) {
	cases := []struct {
		name string
		rows []claudeRow
		want []string
	}{
		{"C13 C18 alias gives the full ID", []claudeRow{{"fable", "claude-fable-5-2"}}, []string{"claude-fable-5-2"}},
		{"C16 two aliases of one ID are one row", []claudeRow{{"default", "claude-opus-5-5"}, {"opus", "claude-opus-5-5"}}, []string{"claude-opus-5-5"}},
		{"C17 a suffix stays", []claudeRow{{"claude-fable-5-2[1m]", "claude-fable-5-2"}}, []string{"claude-fable-5-2[1m]"}},
		{"C19 absent resolvedModel gives value", []claudeRow{{"opus", ""}}, []string{"opus"}},
		{"C23 alias first", []claudeRow{{"fable", "claude-fable-5-2"}, {"claude-fable-5-2[1m]", "claude-fable-5-2"}}, []string{"claude-fable-5-2", "claude-fable-5-2[1m]"}},
		{"C23 suffix first", []claudeRow{{"claude-fable-5-2[1m]", "claude-fable-5-2"}, {"fable", "claude-fable-5-2"}}, []string{"claude-fable-5-2[1m]", "claude-fable-5-2"}},
		{"C24 signed out", []claudeRow{{"default", "claude-opus-5-5"}, {"opus", "claude-opus-5-5"}, {"fable", "claude-fable-5-2"}, {"sonnet", "claude-sonnet-5-5"}, {"haiku", "claude-haiku-5-5"}},
			[]string{"claude-opus-5-5", "claude-fable-5-2", "claude-sonnet-5-5", "claude-haiku-5-5"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeClaude(t, claudeSuccess(tc.rows...))
			models, err := claudeModels(t, nil)
			if err != nil || !slices.Equal(models, tc.want) {
				t.Fatalf("models = %v, err = %v; want %v", models, err, tc.want)
			}
		})
	}
}

// C19: an empty resolvedModel gives value.
func TestClaudeModelsEmptyResolvedModelGivesValue(t *testing.T) {
	fakeClaude(t, strings.Replace(claudeSuccess(claudeRow{"opus", ""}), `"value":"opus"`, `"value":"opus","resolvedModel":""`, 1))
	models, err := claudeModels(t, nil)
	if err != nil || !slices.Equal(models, []string{"opus"}) {
		t.Fatalf("models = %v, err = %v; want [opus]", models, err)
	}
}

// C7, C8, and C12: the failures of a Claude reply.
func TestClaudeModelsFailures(t *testing.T) {
	cases := []struct {
		name, line, want string
	}{
		{"C7 no rows", claudeSuccess(), "claude: the reply has no models"},
		{"C7 no models field", `{"type":"control_response","response":{"subtype":"success","request_id":"{{ID}}","response":{}}}`, "claude: the reply has no models"},
		{"C12 row with no name", claudeSuccess(claudeRow{"", ""}), "claude: a model row has no name"},
		{"C12 reply of an unknown form", `{"type":"control_response","response":{"subtype":"success","request_id":"{{ID}}","response":{"models":{"SECRET":1}}}}`, "claude: the initialize reply has an unknown form"},
		{"C8 error reply", `{"type":"control_response","response":{"subtype":"error","request_id":"{{ID}}","error":"the error message","error_code":"SECRET-CODE"}}`, "claude: initialize failed: the error message"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeClaude(t, tc.line)
			logger, buf := jsonLogger()
			models, err := claudeModels(t, logger)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("models = %v, err = %v; want %q", models, err, tc.want)
			}
			if strings.Contains(buf.String(), "SECRET") {
				t.Fatalf("log holds reply data: %s", buf)
			}
		})
	}
}

// C11: a message, and a reply with another request ID, come first.
func TestClaudeModelsIgnoresOtherMessages(t *testing.T) {
	fakeClaude(t,
		`{"type":"system","subtype":"init"}`,
		strings.ReplaceAll(claudeSuccess(claudeRow{"wrong", "claude-wrong"}), "{{ID}}", "other-1"),
		claudeSuccess(claudeRow{"opus", "claude-opus-5-5"}),
	)
	models, err := claudeModels(t, nil)
	if err != nil || !slices.Equal(models, []string{"claude-opus-5-5"}) {
		t.Fatalf("models = %v, err = %v; want [claude-opus-5-5]", models, err)
	}
}

// C8 and finding 1 of review round 1: an error reply before the limit stays
// the cause when the wait for the exit of the CLI passes the limit.
func TestClaudeModelsKeepsAnErrorReplyWhenTheExitWaitPassesTheLimit(t *testing.T) {
	shorten(t, &modelsTimeout, fakeLimit+300*time.Millisecond)
	shorten(t, &exitWait, fakeLimit+800*time.Millisecond)
	notes := fakeClaude(t, `{"type":"control_response","response":{"subtype":"error","request_id":"{{ID}}","error":"explicit init failure"}}`)
	t.Setenv("HIVE_FAKE_STAY", "1")
	logger, buf := jsonLogger()
	_, err := claudeModels(t, logger)
	if err == nil || err.Error() != "claude: initialize failed: explicit init failure" {
		t.Fatalf("err = %v; want the error message field of the reply", err)
	}
	events := logEvents(t, buf, "external process")
	if len(events) != 1 || events[0]["error"] != "claude: initialize failed: explicit init failure" {
		t.Fatalf("events = %v; want the error message field", events)
	}
	if strings.Contains(buf.String(), "no model list within") {
		t.Fatalf("log holds the limit cause: %s", buf)
	}
	waitGone(t, notes, "pid")
}

// C28: the log holds no reply data, except the error message field.
func TestClaudeModelsLogsNoReplyData(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		fakeClaude(t, claudeSuccess(claudeRow{"opus", "claude-opus-5-5"}, claudeRow{"fable", "claude-fable-5-2"}))
		logger, buf := jsonLogger()
		if _, err := claudeModels(t, logger); err != nil {
			t.Fatal(err)
		}
		events := logEvents(t, buf, "external process")
		if len(events) != 1 || events[0]["binary"] != "claude" || events[0]["rows"] != float64(2) {
			t.Fatalf("events = %v; want one event with rows 2", events)
		}
		if strings.Contains(buf.String(), "SECRET") {
			t.Fatalf("log holds reply data: %s", buf)
		}
	})
	t.Run("error", func(t *testing.T) {
		fakeClaude(t, `{"type":"control_response","response":{"subtype":"error","request_id":"{{ID}}","error":"MESSAGE-FIELD","error_code":"SECRET-CODE","account":{"email":"SECRET-ACCOUNT"}}}`)
		logger, buf := jsonLogger()
		_, err := claudeModels(t, logger)
		if err == nil || err.Error() != "claude: initialize failed: MESSAGE-FIELD" {
			t.Fatalf("err = %v; want the error message field", err)
		}
		events := logEvents(t, buf, "external process")
		if len(events) != 1 || events[0]["error"] != "claude: initialize failed: MESSAGE-FIELD" || events[0]["rows"] != float64(0) {
			t.Fatalf("events = %v; want one event with the error message field", events)
		}
		if strings.Contains(buf.String(), "SECRET") {
			t.Fatalf("log holds reply data: %s", buf)
		}
	})
}

// C25: CLAUDE_CONFIG_DIR reaches the CLI unchanged.
func TestClaudeModelsKeepsTheConfigDirectory(t *testing.T) {
	notes := fakeClaude(t, claudeSuccess(claudeRow{"opus", "claude-opus-5-5"}))
	t.Setenv("CLAUDE_CONFIG_DIR", "/some/other/config")
	if _, err := claudeModels(t, nil); err != nil {
		t.Fatal(err)
	}
	if got := readNote(t, notes, "claude_config"); got != "/some/other/config" {
		t.Fatalf("CLAUDE_CONFIG_DIR = %q; want /some/other/config", got)
	}
}
