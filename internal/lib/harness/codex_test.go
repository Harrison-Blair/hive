package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// codexModel is the installed model that the live check requests.
const codexModel = "gpt-6.1-sol"

func TestCodexBypassApprovalsAndSandbox(t *testing.T) {
	profile, err := Lookup("codex")
	if err != nil {
		t.Fatal(err)
	}
	args := profile.Args("", nil)
	for _, arg := range args {
		if arg == "--dangerously-bypass-approvals-and-sandbox" {
			return
		}
	}
	t.Fatalf("Args() = %#v; want --dangerously-bypass-approvals-and-sandbox", args)
}

func TestCodexArgs(t *testing.T) {
	profile, err := Lookup("codex")
	if err != nil {
		t.Fatalf("Lookup(codex) error = %v", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(codex) profile = nil")
	}
	if got, want := profile.Kind(), "codex"; got != want {
		t.Fatalf("Kind() = %q; want %q", got, want)
	}
	cases := []struct {
		name  string
		model string
		extra []string
		want  []string
	}{
		{name: "no model", model: "", extra: nil, want: []string{"--no-daemon", "--dangerously-bypass-approvals-and-sandbox", "-c", "check_for_update_on_startup=false"}},
		{name: "model", model: codexModel, extra: nil, want: []string{"--no-daemon", "--dangerously-bypass-approvals-and-sandbox", "--model", codexModel, "-c", "check_for_update_on_startup=false"}},
		{name: "extra only", model: "", extra: []string{"--approve-for-me"}, want: []string{"--no-daemon", "--dangerously-bypass-approvals-and-sandbox", "-c", "check_for_update_on_startup=false", "--approve-for-me"}},
		{name: "model and extra", model: codexModel, extra: []string{"--sandbox", "workspace-write"}, want: []string{"--no-daemon", "--dangerously-bypass-approvals-and-sandbox", "--model", codexModel, "-c", "check_for_update_on_startup=false", "--sandbox", "workspace-write"}},
		{name: "colon model", model: "gpt-6.1-sol:high", extra: nil, want: []string{"--no-daemon", "--dangerously-bypass-approvals-and-sandbox", "--model", "gpt-6.1-sol:high", "-c", "check_for_update_on_startup=false"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := profile.Args(test.model, test.extra)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("Args(%q, %#v) = %#v; want %#v", test.model, test.extra, got, test.want)
			}
			if len(got) == 0 || got[0] != "--no-daemon" {
				t.Fatalf("Args(%q, %#v) = %#v; want --no-daemon first", test.model, test.extra, got)
			}
		})
	}
	modelArgs := profile.Args(codexModel, nil)
	if count := len(modelArgs); count != 6 {
		t.Fatalf("Args(codex model) = %#v; want 6 arguments", modelArgs)
	}
	if modelArgs[2] != "--model" || modelArgs[3] != codexModel {
		t.Fatalf("Args(codex model) = %#v; want the model as one unchanged argument", modelArgs)
	}
}

func TestCodexTimeouts(t *testing.T) {
	profile, err := Lookup("codex")
	if err != nil {
		t.Fatalf("Lookup(codex) error = %v", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(codex) profile = nil")
	}
	if err := Check(profile); err != nil {
		t.Fatalf("Check(codex) error = %v", err)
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

func TestCodexProcessNames(t *testing.T) {
	profile, err := Lookup("codex")
	if err != nil {
		t.Fatalf("Lookup(codex) error = %v", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(codex) profile = nil")
	}
	names := map[string]bool{}
	for _, name := range profile.ProcessNames() {
		names[name] = true
	}
	if !names["codex"] {
		t.Fatalf("ProcessNames() = %#v; want codex", profile.ProcessNames())
	}
	for _, generic := range []string{"node", "python", "sh", "bash"} {
		if names[generic] {
			t.Fatalf("ProcessNames() = %#v; must reject %q", profile.ProcessNames(), generic)
		}
	}
}

func TestCodexLookup(t *testing.T) {
	profile, err := Lookup("codex")
	if err != nil {
		t.Fatalf("Lookup(codex) error = %v; want nil", err)
	}
	if profile == nil {
		t.Fatalf("Lookup(codex) profile = nil; want a profile")
	}
	if profile.Kind() != "codex" {
		t.Fatalf("Kind() = %q; want codex", profile.Kind())
	}
	found := false
	for _, kind := range KnownKinds() {
		if kind == "codex" {
			found = true
		}
	}
	if !found {
		t.Fatalf("KnownKinds() = %#v; want codex", KnownKinds())
	}
}

// codexScript is the behavior of the codex-app fake: the lines after the
// initialize request, and one entry for each model/list request.
type codexScript struct {
	Init  []string    `json:"init"`
	Pages []codexStep `json:"pages"`
}

// codexStep is one model/list request: the cursor that the request must
// carry ("" for none), the lines of the reply, and Hang to never reply.
type codexStep struct {
	Cursor  string   `json:"cursor"`
	Lines   []string `json:"lines"`
	Hang    bool     `json:"hang"`
	DelayMS int      `json:"delay_ms"`
}

func init() {
	// codex-app checks each request of hive against the codex app-server
	// protocol and the script of HIVE_FAKE_SCRIPT. It replaces {{ID}} in a
	// line with the ID of the request. On a wrong request it exits with 3
	// and no reply.
	fakeScenarios["codex-app"] = func(f *fakeCLI) int {
		var script codexScript
		if err := json.Unmarshal([]byte(os.Getenv("HIVE_FAKE_SCRIPT")), &script); err != nil {
			return 98
		}
		reply := func(lines []string, id any) {
			raw, _ := json.Marshal(id)
			for _, line := range lines {
				f.write(strings.ReplaceAll(line, "{{ID}}", string(raw)))
			}
		}
		request := f.read()
		params, _ := request["params"].(map[string]any)
		client, _ := params["clientInfo"].(map[string]any)
		name, _ := client["name"].(string)
		version, _ := client["version"].(string)
		if request["method"] != "initialize" || request["id"] == nil || name == "" || version == "" {
			return 3
		}
		if _, ok := params["capabilities"].(map[string]any); !ok {
			return 3
		}
		ids := []any{request["id"]}
		reply(script.Init, request["id"])
		request = f.read()
		if len(script.Pages) == 0 {
			// The initialize reply was an error: note each later request.
			if request != nil {
				f.note("after-error", fmt.Sprint(request["method"]))
			}
			f.waitEOF()
			return 0
		}
		if request["method"] != "initialized" || request["id"] != nil {
			return 3
		}
		for _, step := range script.Pages {
			request = f.read()
			params, _ := request["params"].(map[string]any)
			want := map[string]any{"limit": float64(100), "includeHidden": false}
			if step.Cursor != "" {
				want["cursor"] = step.Cursor
			}
			if request["method"] != "model/list" || request["id"] == nil || slices.Contains(ids, request["id"]) || !reflect.DeepEqual(params, want) {
				return 3
			}
			ids = append(ids, request["id"])
			f.note(fmt.Sprintf("page-%d", len(ids)-1), "requested")
			time.Sleep(time.Duration(step.DelayMS) * time.Millisecond)
			if step.Hang {
				time.Sleep(30 * time.Second)
				return 0
			}
			reply(step.Lines, request["id"])
		}
		f.waitEOF()
		return 0
	}
}

// codexInitOK is a success reply to initialize.
const codexInitOK = `{"id":{{ID}},"result":{"userAgent":"SECRET-AGENT","codexHome":"/SECRET-HOME"}}`

// codexPage is a success reply to model/list with models and nextCursor
// next ("" for null). Each row holds reply data with the marker SECRET.
func codexPage(next string, models ...string) string {
	var data []string
	for _, model := range models {
		data = append(data, `{"id":`+strconv.Quote(model)+`,"model":`+strconv.Quote(model)+`,"displayName":"SECRET-NAME","hidden":false}`)
	}
	cursor := "null"
	if next != "" {
		cursor = strconv.Quote(next)
	}
	return `{"id":{{ID}},"result":{"data":[` + strings.Join(data, ",") + `],"nextCursor":` + cursor + `}}`
}

// codexError is an error reply with message and reply data in data.
func codexError(message string) string {
	return `{"id":{{ID}},"error":{"code":-32600,"message":` + strconv.Quote(message) + `,"data":{"account":"SECRET-ACCOUNT"}}}`
}

// fakeCodexApp puts a fake codex on PATH that follows script.
func fakeCodexApp(t *testing.T, script codexScript) string {
	t.Helper()
	notes := installFake(t, "codex", "codex-app")
	raw, err := json.Marshal(script)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HIVE_FAKE_SCRIPT", string(raw))
	return notes
}

func codexModels(t *testing.T, logger *slog.Logger) ([]string, error) {
	t.Helper()
	profile, err := Lookup("codex")
	if err != nil {
		t.Fatal(err)
	}
	return profile.Models(context.Background(), logger)
}

var codexProbeRows = []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gpt-6.1-sol", "gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-5.6-luna"}

// C5 and R4: codex alone on PATH, the handshake, and the rows of the probe of
// 2026-12-06 in the order of Codex.
func TestCodexModelsListsTheRowsInTheOrderOfCodex(t *testing.T) {
	notes := fakeCodexApp(t, codexScript{Init: []string{codexInitOK}, Pages: []codexStep{{Lines: []string{codexPage("", codexProbeRows...)}}}})
	logger, buf := jsonLogger()
	models, err := codexModels(t, logger)
	if err != nil || !slices.Equal(models, codexProbeRows) {
		t.Fatalf("models = %v, err = %v; want %v", models, err, codexProbeRows)
	}
	if got := readNote(t, notes, "argv"); got != "app-server\x00--listen\x00stdio://" {
		t.Fatalf("argv = %q; want app-server --listen stdio://", got)
	}
	events := logEvents(t, buf, "external process")
	if len(events) != 1 || events[0]["binary"] != "codex" || events[0]["rows"] != float64(8) {
		t.Fatalf("events = %v; want one event with rows 8", events)
	}
	// C28: the log holds no reply data.
	if strings.Contains(buf.String(), "SECRET") {
		t.Fatalf("log holds reply data: %s", buf)
	}
}

// C9 and R5: the second page comes only after a request with the cursor of
// the first.
func TestCodexModelsReadsEachPage(t *testing.T) {
	fakeCodexApp(t, codexScript{Init: []string{codexInitOK}, Pages: []codexStep{
		{Lines: []string{codexPage("cursor-1", "gpt-6.2-sol", "gpt-6.2-astra")}},
		{Cursor: "cursor-1", Lines: []string{codexPage("cursor-2", "gpt-6.1-terra")}},
		{Cursor: "cursor-2", Lines: []string{codexPage("", "gpt-6-sol")}},
	}})
	models, err := codexModels(t, nil)
	want := []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gpt-6-sol"}
	if err != nil || !slices.Equal(models, want) {
		t.Fatalf("models = %v, err = %v; want %v", models, err, want)
	}
}

// C11: a notification, and a reply with another ID, come before the reply.
func TestCodexModelsIgnoresOtherMessages(t *testing.T) {
	notification := `{"method":"remoteControl/status/changed","params":{"status":"SECRET"}}`
	other := `{"id":999,"result":{"data":[{"model":"wrong"}],"nextCursor":null}}`
	fakeCodexApp(t, codexScript{Init: []string{notification, other, codexInitOK}, Pages: []codexStep{
		{Lines: []string{notification, other, codexPage("", "gpt-6-sol")}},
	}})
	models, err := codexModels(t, nil)
	if err != nil || !slices.Equal(models, []string{"gpt-6-sol"}) {
		t.Fatalf("models = %v, err = %v; want [gpt-6-sol]", models, err)
	}
}

// C7, C8, C10, and C12: the failures of a Codex reply. No partial list.
func TestCodexModelsFailures(t *testing.T) {
	cases := []struct {
		name   string
		script codexScript
		want   string
	}{
		{"C8 initialize error", codexScript{Init: []string{codexError("Invalid request: missing field `clientInfo`")}},
			"codex: initialize failed: Invalid request: missing field `clientInfo`"},
		{"C8 model/list error", codexScript{Init: []string{codexInitOK}, Pages: []codexStep{{Lines: []string{codexError("list broke")}}}},
			"codex: model/list failed: list broke"},
		{"C10 second page error", codexScript{Init: []string{codexInitOK}, Pages: []codexStep{
			{Lines: []string{codexPage("cursor-1", "gpt-6.2-sol")}},
			{Cursor: "cursor-1", Lines: []string{codexError("page broke")}},
		}}, "codex: model/list failed: page broke"},
		{"C7 no rows", codexScript{Init: []string{codexInitOK}, Pages: []codexStep{{Lines: []string{codexPage("")}}}},
			"codex: the reply has no models"},
		{"C12 row with no model", codexScript{Init: []string{codexInitOK}, Pages: []codexStep{{Lines: []string{`{"id":{{ID}},"result":{"data":[{"id":"x","model":""}],"nextCursor":null}}`}}}},
			"codex: a model row has no name"},
		{"C12 reply with no result", codexScript{Init: []string{codexInitOK}, Pages: []codexStep{{Lines: []string{`{"id":{{ID}}}`}}}},
			"codex: the model/list reply has an unknown form"},
		{"C12 error that is not an object", codexScript{Init: []string{codexInitOK}, Pages: []codexStep{{Lines: []string{`{"id":{{ID}},"error":"SECRET-TEXT"}`}}}},
			"codex: the model/list reply has an unknown form"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			notes := fakeCodexApp(t, tc.script)
			logger, buf := jsonLogger()
			models, err := codexModels(t, logger)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("models = %v, err = %v; want %q", models, err, tc.want)
			}
			if got := readNote(t, notes, "after-error"); got != "" {
				t.Fatalf("hive sent %s after the initialize error", got)
			}
			// C28: the log holds the error message field and no other reply data.
			events := logEvents(t, buf, "external process")
			if len(events) != 1 || events[0]["error"] != tc.want {
				t.Fatalf("events = %v; want one event with %q", events, tc.want)
			}
			if strings.Contains(buf.String(), "SECRET") {
				t.Fatalf("log holds reply data: %s", buf)
			}
		})
	}
}

// C8 and finding 1 of review round 1, for Codex: a model/list error before
// the limit stays the cause when the exit wait passes the limit.
func TestCodexModelsKeepsAnErrorReplyWhenTheExitWaitPassesTheLimit(t *testing.T) {
	shorten(t, &modelsTimeout, fakeLimit+300*time.Millisecond)
	shorten(t, &exitWait, fakeLimit+800*time.Millisecond)
	notes := fakeCodexApp(t, codexScript{Init: []string{codexInitOK}, Pages: []codexStep{{Lines: []string{codexError("explicit list failure")}}}})
	t.Setenv("HIVE_FAKE_STAY", "1")
	_, err := codexModels(t, nil)
	if err == nil || err.Error() != "codex: model/list failed: explicit list failure" {
		t.Fatalf("err = %v; want the error message field of the reply", err)
	}
	waitGone(t, notes, "pid")
}

// C10 and finding 3 of review round 1: one limit for all pages. Each page is
// within the limit alone, and the two together are not.
func TestCodexModelsHasOneLimitForAllPages(t *testing.T) {
	limit := fakeLimit + 400*time.Millisecond
	shorten(t, &modelsTimeout, limit)
	delay := int((limit/2 + 100*time.Millisecond).Milliseconds())
	notes := fakeCodexApp(t, codexScript{Init: []string{codexInitOK}, Pages: []codexStep{
		{DelayMS: delay, Lines: []string{codexPage("cursor-1", "gpt-6.2-sol")}},
		{Cursor: "cursor-1", DelayMS: delay, Lines: []string{codexPage("", "gpt-6-sol")}},
	}})
	models, err := codexModels(t, nil)
	if err == nil || err.Error() != "codex: no model list within "+limit.String() || models != nil {
		t.Fatalf("models = %v, err = %v; want the limit error and no rows", models, err)
	}
	if readNote(t, notes, "page-2") != "requested" {
		t.Fatal("the fake did not get the second model/list request")
	}
}

// C10: the second page is not there at the limit.
func TestCodexModelsSecondPageAtTheLimit(t *testing.T) {
	shorten(t, &modelsTimeout, fakeLimit)
	notes := fakeCodexApp(t, codexScript{Init: []string{codexInitOK}, Pages: []codexStep{
		{Lines: []string{codexPage("cursor-1", "gpt-6.2-sol")}},
		{Cursor: "cursor-1", Hang: true},
	}})
	started := time.Now()
	models, err := codexModels(t, nil)
	if err == nil || err.Error() != "codex: no model list within "+fakeLimit.String() || models != nil {
		t.Fatalf("models = %v, err = %v; want the limit error and no list", models, err)
	}
	if elapsed := time.Since(started); elapsed > fakeLimit+700*time.Millisecond {
		t.Fatalf("elapsed = %s; want at most 700ms more than %s", elapsed, fakeLimit)
	}
	waitGone(t, notes, "pid")
}
