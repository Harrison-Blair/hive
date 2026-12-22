package agenttest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Harrison-Blair/hive/internal/lib/ipc/ipctest"
)

// Request is one request that the fake received.
type Request struct {
	Method string
	Params map[string]any
}

// Workspace is one fake workspace.
type Workspace struct {
	ID       string
	Label    string
	Checkout string
	Linked   bool
	// NoMetadata hides the worktree metadata, as herdr 0.9.5 does for a
	// workspace that workspace.create made.
	NoMetadata bool
	tabs       int
}

// Pane is one fake pane. Each fake tab holds one pane.
type Pane struct {
	ID          string
	WorkspaceID string
	TabID       string
	// TabLabel is the explicit label of the tab of the pane, or empty.
	TabLabel string
	Cwd      string
	// ForegroundCwd is the directory of the foreground process, or empty.
	ForegroundCwd string
	Status        string
	Name          string
	Kind          string
	// Process is the name of the foreground process that pane.process_info
	// gives, or empty for Kind.
	Process string
	Args    []string
	Env     map[string]string
	// StartEnv is a copy of Env when agent.start ran in the pane.
	StartEnv map[string]string
	Prompts  []string
	// Session is the native session ID that herdr reports as agent_session.
	Session string
	// PID is the process ID that pane.process_info gives for the agent.
	PID int
	// ShellPID is the process ID of the shell, or 0 for PID - 1.
	ShellPID int
	// NoArgv makes pane.process_info give no arguments, as herdr does for a
	// process that it cannot read.
	NoArgv bool
	// Output is the terminal text that pane.read gives. A read gives its
	// last lines.
	Output string
	// ready is true when herdr reports interactive_ready for the agent.
	ready bool
	// pending counts the agent.get calls that still see the launch.
	pending int
}

type failure struct{ code, message string }

// Herdr is the fake herdr server.
type Herdr struct {
	t          testing.TB
	listener   net.Listener
	path       string
	mu         sync.Mutex
	workspaces []*Workspace
	panes      []*Pane
	requests   []Request
	failures   map[string][]failure
	before     map[string]func()
	after      map[string]func()
	nextWS     int
	nextPane   int
	// PaneAliases maps retired IDs to current IDs for pane.get and
	// pane.process_info. Agent targets require the current ID.
	PaneAliases map[string]string
	// StartStatus is the status that agent.wait gives after agent.start.
	StartStatus string
	// WaitStatus is the status that a prompt with a wait, or an agent.wait
	// for a settled status, gives.
	WaitStatus string
	// StartSession is the session ID that an agent gets when it is ready.
	StartSession string
	// LaunchSession is the session ID that only the agent.start reply gives.
	LaunchSession string
	// PendingSession is the session ID that only the agent.get replies before
	// the agent is ready give.
	PendingSession string
	// NoTurn makes an agent.wait for working time out: the agent starts no
	// turn.
	NoTurn bool
	// PromptSession is the session ID that only the agent.prompt reply gives.
	PromptSession string
}

// NewHerdr starts a fake herdr server and sets HERDR_SOCKET_PATH. It also sets
// a new directory for ListenClaude and ListenPi.
func NewHerdr(t testing.TB) *Herdr {
	t.Helper()
	path := filepath.Join(t.TempDir(), "herdr.sock")
	listener, err := ipctest.ListenHerdr(path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	fake := &Herdr{t: t, listener: listener, path: path, failures: map[string][]failure{}, before: map[string]func(){}, after: map[string]func(){}, StartStatus: "idle", WaitStatus: "idle"}
	t.Setenv("HERDR_SOCKET_PATH", path)
	setInboxes(t)
	go fake.serve()
	t.Cleanup(func() { _ = listener.Close() })
	return fake
}

// AddWorkspace adds a workspace with one tab and one pane. A non-empty
// checkout gives the workspace worktree metadata.
func (h *Herdr) AddWorkspace(label, checkout string, linked bool) (*Workspace, *Pane) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.addWorkspace(label, checkout, linked)
}

// AddPane adds a tab with one pane to a workspace.
func (h *Herdr) AddPane(workspaceID, cwd string) *Pane {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.addPane(h.workspace(workspaceID), cwd, nil)
}

// SetStatus sets the agent status of one pane.
func (h *Herdr) SetStatus(paneID, status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pane(paneID).Status = status
}

// SetForegroundCwd sets the directory of the foreground process of one pane.
func (h *Herdr) SetForegroundCwd(paneID, cwd string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pane(paneID).ForegroundCwd = cwd
}

// StartAgent puts a named agent of kind with status in one pane.
func (h *Herdr) StartAgent(paneID, name, kind, status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pane := h.pane(paneID)
	pane.Name, pane.Kind, pane.Status = name, kind, status
	pane.ready = status != "blocked"
}

// SetArgs sets the start arguments of the agent of one pane, as
// pane.process_info shows them in its argv.
func (h *Herdr) SetArgs(paneID string, args []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pane(paneID).Args = args
}

// SetProcess sets the name of the foreground process of one pane, for a pane
// whose process differs from the agent kind that herdr reports.
func (h *Herdr) SetProcess(paneID, name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pane(paneID).Process = name
}

// SetSession sets the agent session ID of one pane.
func (h *Herdr) SetSession(paneID, session string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pane(paneID).Session = session
}

// SetOutput sets the terminal text that pane.read gives for one pane.
func (h *Herdr) SetOutput(paneID, output string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pane(paneID).Output = output
}

// ClosePane removes one pane, as a user who closes it by hand.
func (h *Herdr) ClosePane(paneID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closePane(paneID)
}

// Fail makes the next call of method fail with code and message.
func (h *Herdr) Fail(method, code, message string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failures[method] = append(h.failures[method], failure{code, message})
}

// Before makes each later call of method run fn first, outside the lock of
// the fake, so fn can call the fake or hive.
func (h *Herdr) Before(method string, fn func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.before[method] = fn
}

// After makes each later call of method run fn after the fake handles it
// and before the fake replies, outside the lock of the fake.
func (h *Herdr) After(method string, fn func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.after[method] = fn
}

// Workspaces returns a copy of each workspace.
func (h *Herdr) Workspaces() []Workspace {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Workspace, 0, len(h.workspaces))
	for _, ws := range h.workspaces {
		out = append(out, *ws)
	}
	return out
}

// Pane returns a copy of one pane and whether it exists.
func (h *Herdr) Pane(paneID string) (Pane, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pane := h.pane(paneID)
	if pane == nil {
		return Pane{}, false
	}
	return *pane, true
}

// Methods returns the method of each request in the order of arrival.
func (h *Herdr) Methods() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.requests))
	for _, request := range h.requests {
		out = append(out, request.Method)
	}
	return out
}

// Requests returns each request of one method.
func (h *Herdr) Requests(method string) []Request {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Request
	for _, request := range h.requests {
		if request.Method == method {
			out = append(out, request)
		}
	}
	return out
}

func envParam(params map[string]any) map[string]string {
	env := map[string]string{}
	if raw, ok := params["env"].(map[string]any); ok {
		for key, value := range raw {
			env[key], _ = value.(string)
		}
	}
	return env
}

func (h *Herdr) addWorkspace(label, checkout string, linked bool) (*Workspace, *Pane) {
	h.nextWS++
	ws := &Workspace{ID: fmt.Sprintf("w%d", h.nextWS), Label: label, Checkout: checkout, Linked: linked}
	if ws.Label == "" {
		ws.Label = filepath.Base(checkout)
	}
	h.workspaces = append(h.workspaces, ws)
	return ws, h.addPane(ws, checkout, nil)
}

func (h *Herdr) addPane(ws *Workspace, cwd string, env map[string]string) *Pane {
	h.nextPane++
	ws.tabs++
	pane := &Pane{
		ID:          fmt.Sprintf("%s:p%d", ws.ID, h.nextPane),
		WorkspaceID: ws.ID,
		TabID:       fmt.Sprintf("%s:t%d", ws.ID, ws.tabs),
		Cwd:         cwd,
		Status:      "unknown",
		Env:         env,
		PID:         1000 + h.nextPane,
	}
	h.panes = append(h.panes, pane)
	return pane
}

func (h *Herdr) workspace(id string) *Workspace {
	for _, ws := range h.workspaces {
		if ws.ID == id {
			return ws
		}
	}
	return nil
}

func (h *Herdr) pane(id string) *Pane {
	for _, pane := range h.panes {
		if pane.ID == id || (pane.Name != "" && pane.Name == id) {
			return pane
		}
	}
	return nil
}

func (h *Herdr) closePane(id string) {
	for index, pane := range h.panes {
		if pane.ID != id {
			continue
		}
		h.panes = append(h.panes[:index], h.panes[index+1:]...)
		for _, other := range h.panes {
			if other.WorkspaceID == pane.WorkspaceID {
				return
			}
		}
		h.closeWorkspace(pane.WorkspaceID)
		return
	}
}

func (h *Herdr) closeWorkspace(id string) {
	kept := h.panes[:0]
	for _, pane := range h.panes {
		if pane.WorkspaceID != id {
			kept = append(kept, pane)
		}
	}
	h.panes = kept
	for index, ws := range h.workspaces {
		if ws.ID == id {
			h.workspaces = append(h.workspaces[:index], h.workspaces[index+1:]...)
			return
		}
	}
}

func (h *Herdr) serve() {
	for {
		conn, err := h.listener.Accept()
		if err != nil {
			return
		}
		go h.handle(conn)
	}
}

type serverError struct{ code, message string }

func (h *Herdr) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	var request struct {
		ID     string         `json:"id"`
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(line, &request); err != nil {
		return
	}
	result, failed := h.dispatch(request.Method, request.Params)
	h.mu.Lock()
	after := h.after[request.Method]
	h.mu.Unlock()
	if after != nil {
		after()
	}
	reply := map[string]any{"id": request.ID}
	if failed != nil {
		reply["error"] = map[string]string{"code": failed.code, "message": failed.message}
	} else {
		reply["result"] = result
	}
	data, _ := json.Marshal(reply)
	_, _ = conn.Write(append(data, '\n'))
}

func (h *Herdr) dispatch(method string, params map[string]any) (any, *serverError) {
	if method == "ping" {
		return map[string]any{"type": "pong", "version": "0.9.5", "protocol": 22}, nil
	}
	h.mu.Lock()
	before := h.before[method]
	h.mu.Unlock()
	if before != nil {
		before()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.requests = append(h.requests, Request{Method: method, Params: params})
	if list := h.failures[method]; len(list) > 0 {
		h.failures[method] = list[1:]
		return nil, &serverError{list[0].code, list[0].message}
	}
	text := func(key string) string { value, _ := params[key].(string); return value }
	paneOf := func() (*Pane, *serverError) {
		id := text("pane_id")
		if current, ok := h.PaneAliases[id]; ok && (method == "pane.get" || method == "pane.process_info") {
			id = current
		}
		pane := h.pane(id)
		if pane == nil {
			return nil, &serverError{"pane_not_found", "pane " + text("pane_id") + " not found"}
		}
		return pane, nil
	}
	switch method {
	case "workspace.create":
		ws, pane := h.addWorkspace(text("label"), text("cwd"), false)
		ws.NoMetadata = true
		pane.Env = envParam(params)
		return map[string]any{"type": "workspace_created", "workspace": h.workspaceInfo(ws), "tab": tabInfo(pane), "root_pane": paneInfo(pane)}, nil
	case "workspace.close":
		if h.workspace(text("workspace_id")) == nil {
			return nil, &serverError{"workspace_not_found", "workspace not found"}
		}
		h.closeWorkspace(text("workspace_id"))
		return map[string]any{"type": "ok"}, nil
	case "tab.create":
		ws := h.workspace(text("workspace_id"))
		if ws == nil {
			return nil, &serverError{"workspace_not_found", "workspace not found"}
		}
		pane := h.addPane(ws, text("cwd"), envParam(params))
		pane.TabLabel = text("label")
		return map[string]any{"type": "tab_created", "tab": tabInfo(pane), "root_pane": paneInfo(pane)}, nil
	case "tab.rename":
		for _, pane := range h.panes {
			if pane.TabID == text("tab_id") {
				pane.TabLabel = text("label")
				return map[string]any{"type": "tab_info", "tab": tabInfo(pane)}, nil
			}
		}
		return nil, &serverError{"tab_not_found", "tab " + text("tab_id") + " not found"}
	case "worktree.list":
		source, entries, failed := h.listWorktrees(text("cwd"))
		if failed != nil {
			return nil, failed
		}
		return map[string]any{"type": "worktree_list", "source": source, "worktrees": entries}, nil
	case "worktree.open":
		source, entries, failed := h.listWorktrees(text("cwd"))
		if failed != nil {
			return nil, failed
		}
		if source["source_checkout_path"] != source["repo_root"] {
			return nil, &serverError{"linked_worktree_source", "start from repo parent workspace"}
		}
		for _, entry := range entries {
			if canonical(stringField(entry, "path")) != canonical(text("path")) {
				continue
			}
			ws := h.workspace(stringField(entry, "open_workspace_id"))
			already := ws != nil
			var pane *Pane
			if ws == nil {
				ws, pane = h.addWorkspace("", text("path"), entry["is_linked_worktree"] == true)
			} else {
				for _, candidate := range h.panes {
					if candidate.WorkspaceID == ws.ID {
						pane = candidate
						break
					}
				}
			}
			ws.NoMetadata = false
			return map[string]any{"type": "worktree_opened", "workspace": h.workspaceInfo(ws), "tab": tabInfo(pane), "root_pane": paneInfo(pane), "worktree": entry, "already_open": already}, nil
		}
		return nil, &serverError{"worktree_not_found", "worktree path not found"}
	case "pane.get", "pane.focus":
		pane, failed := paneOf()
		if failed != nil {
			return nil, failed
		}
		return map[string]any{"type": "pane_info", "pane": paneInfo(pane)}, nil
	case "pane.list":
		if text("workspace_id") != "" && h.workspace(text("workspace_id")) == nil {
			return nil, &serverError{"workspace_not_found", "workspace " + text("workspace_id") + " not found"}
		}
		panes := []any{}
		for _, pane := range h.panes {
			if text("workspace_id") == "" || pane.WorkspaceID == text("workspace_id") {
				panes = append(panes, paneInfo(pane))
			}
		}
		return map[string]any{"type": "pane_list", "panes": panes}, nil
	case "pane.process_info":
		pane, failed := paneOf()
		if failed != nil {
			return nil, failed
		}
		processes := []any{}
		name := pane.Process
		if name == "" {
			name = pane.Kind
		}
		name = processName(name)
		if name != "" {
			process := map[string]any{"pid": pane.PID, "name": name}
			if !pane.NoArgv {
				process["argv"] = append([]string{name}, pane.Args...)
			}
			processes = append(processes, process)
		}
		shell := pane.ShellPID
		if shell == 0 {
			shell = pane.PID - 1
		}
		return map[string]any{"type": "pane_process_info", "process_info": map[string]any{
			"pane_id": pane.ID, "shell_pid": shell, "foreground_process_group_id": pane.PID, "foreground_processes": processes,
		}}, nil
	case "pane.read":
		pane, failed := paneOf()
		if failed != nil {
			return nil, failed
		}
		lines := strings.Split(pane.Output, "\n")
		limit, _ := params["lines"].(float64)
		truncated := len(lines) > int(limit)
		if truncated {
			lines = lines[len(lines)-int(limit):]
		}
		return map[string]any{"type": "pane_read", "read": map[string]any{
			"pane_id": pane.ID, "workspace_id": pane.WorkspaceID, "tab_id": pane.TabID, "source": text("source"),
			"format": text("format"), "text": strings.Join(lines, "\n"), "revision": 0, "truncated": truncated,
		}}, nil
	case "pane.close":
		if _, failed := paneOf(); failed != nil {
			return nil, failed
		}
		h.closePane(text("pane_id"))
		return map[string]any{"type": "ok"}, nil
	case "agent.start":
		pane, failed := paneOf()
		if failed != nil {
			return nil, &serverError{"agent_pane_not_found", failed.message}
		}
		pane.StartEnv = maps.Clone(pane.Env)
		if pane.Kind != "" {
			return nil, &serverError{"agent_pane_busy", "agent target pane " + pane.ID + " is not an available shell"}
		}
		pane.Name, pane.Kind = text("name"), text("kind")
		// As herdr 0.9.5 does, the launch keeps the shell status until the
		// agent settles, and agent.get sees the launch for a short time.
		pane.Status, pane.ready, pane.pending = "idle", false, 1
		pane.Args = nil
		if raw, ok := params["args"].([]any); ok {
			for _, arg := range raw {
				value, _ := arg.(string)
				pane.Args = append(pane.Args, value)
			}
		}
		argv := append([]string{pane.Kind}, pane.Args...)
		return map[string]any{"type": "agent_started", "agent": withSession(agentInfo(pane), pane.Kind, h.LaunchSession), "argv": argv}, nil
	case "agent.get":
		pane := h.pane(text("target"))
		if pane == nil || pane.Kind == "" {
			return nil, &serverError{"agent_not_found", "agent " + text("target") + " not found"}
		}
		if !pane.ready && pane.pending > 0 {
			pane.pending--
			return map[string]any{"type": "agent_info", "agent": withSession(agentInfo(pane), pane.Kind, h.PendingSession)}, nil
		} else if !pane.ready && pane.Status != "blocked" {
			pane.Status = h.StartStatus
			pane.ready = h.StartStatus != "blocked"
			if pane.ready {
				pane.Session = h.StartSession
			}
		}
		return map[string]any{"type": "agent_info", "agent": agentInfo(pane)}, nil
	case "agent.wait":
		pane := h.pane(text("target"))
		if pane == nil || pane.Kind == "" {
			return nil, &serverError{"agent_not_found", "agent " + text("target") + " not found"}
		}
		until, _ := params["until"].([]any)
		if len(until) == 1 && until[0] == "working" {
			if h.NoTurn {
				return nil, &serverError{"timeout", "timed out waiting for agent status"}
			}
			// A delivered message starts a turn.
			if pane.Status != "blocked" {
				pane.Status = "working"
			}
		} else if pane.Status != "blocked" {
			pane.Status = h.WaitStatus
		}
		return map[string]any{"type": "agent_info", "agent": agentInfo(pane)}, nil
	case "agent.prompt":
		pane := h.pane(text("target"))
		if pane == nil || pane.Kind == "" {
			return nil, &serverError{"agent_not_found", "agent " + text("target") + " not found"}
		}
		if pane.Status == "blocked" {
			return nil, &serverError{"agent_blocked", "agent " + text("target") + " is blocked and requires interactive input"}
		}
		if !pane.ready {
			return nil, &serverError{"agent_not_ready", "agent " + text("target") + " is not an active named agent"}
		}
		pane.Prompts = append(pane.Prompts, text("text"))
		if _, ok := params["wait"]; ok {
			pane.Status = h.WaitStatus
		} else {
			pane.Status = "working"
		}
		return map[string]any{"type": "agent_prompted", "agent": withSession(agentInfo(pane), pane.Kind, h.PromptSession)}, nil
	}
	h.t.Errorf("fake herdr: unexpected method %q", method)
	return nil, &serverError{"unknown_method", method}
}

func (h *Herdr) workspaceInfo(ws *Workspace) map[string]any {
	count := 0
	for _, pane := range h.panes {
		if pane.WorkspaceID == ws.ID {
			count++
		}
	}
	info := map[string]any{
		"workspace_id": ws.ID, "number": 1, "label": ws.Label, "focused": false, "pane_count": count,
		"tab_count": ws.tabs, "active_tab_id": ws.ID + ":t1", "agent_status": "unknown",
	}
	if ws.Checkout != "" && !ws.NoMetadata {
		info["worktree"] = map[string]any{
			"repo_key": ws.Checkout + "/.git", "repo_name": filepath.Base(ws.Checkout), "repo_root": ws.Checkout,
			"checkout_path": ws.Checkout, "is_linked_worktree": ws.Linked,
		}
	}
	return info
}

func tabInfo(pane *Pane) map[string]any {
	label := pane.TabLabel
	if label == "" {
		label = "1"
	}
	return map[string]any{"tab_id": pane.TabID, "workspace_id": pane.WorkspaceID, "number": 1, "label": label, "focused": false, "pane_count": 1, "agent_status": "unknown"}
}

func paneInfo(pane *Pane) map[string]any {
	info := map[string]any{
		"pane_id": pane.ID, "terminal_id": "term_" + pane.ID, "workspace_id": pane.WorkspaceID, "tab_id": pane.TabID,
		"focused": false, "agent_status": pane.Status, "revision": 0, "cwd": pane.Cwd,
	}
	if pane.ForegroundCwd != "" {
		info["foreground_cwd"] = pane.ForegroundCwd
	}
	if pane.Kind != "" {
		info["agent"] = pane.Kind
	}
	return withSession(info, pane.Kind, pane.Session)
}

// withSession adds an agent_session with ID session to info, when session is
// not empty.
func withSession(info map[string]any, kind, session string) map[string]any {
	if session != "" {
		info["agent_session"] = map[string]any{"source": "herdr:" + kind, "agent": kind, "kind": "id", "value": session}
	}
	return info
}

func agentInfo(pane *Pane) map[string]any {
	info := paneInfo(pane)
	info["name"] = pane.Name
	if pane.ready {
		info["interactive_ready"] = true
	}
	return info
}

// GitRepo makes a Git repository with one commit on branch main.
func GitRepo(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	return dir
}

// Home returns the canonical path of a new empty hive home.
func Home(t testing.TB) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return home
}

// RequestCount returns the number of requests that the fake received.
func (h *Herdr) RequestCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.requests)
}

// listWorktrees models Git checkout discovery, including linked sources and
// plain workspaces that herdr can adopt with worktree.open.
func (h *Herdr) listWorktrees(cwd string) (map[string]any, []map[string]any, *serverError) {
	out, err := exec.Command("git", "-C", cwd, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil, nil, &serverError{"not_git_worktree", cwd + " is not inside a git work tree"}
	}
	// herdr finds a root by itself, with the separators of the system. The
	// entries keep the path that git prints.
	checkout := filepath.FromSlash(strings.TrimSpace(string(out)))
	out, err = exec.Command("git", "-C", cwd, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return nil, nil, &serverError{"worktree_list_failed", err.Error()}
	}
	var entries []map[string]any
	for _, block := range strings.Split(strings.TrimSpace(string(out)), "\n\n") {
		entry := map[string]any{"is_bare": false, "is_detached": false, "is_prunable": false, "is_linked_worktree": len(entries) > 0}
		for _, line := range strings.Split(block, "\n") {
			if path, ok := strings.CutPrefix(line, "worktree "); ok {
				entry["path"], entry["label"] = path, filepath.Base(path)
			}
			if branch, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
				entry["branch"] = branch
			}
		}
		for _, ws := range h.workspaces {
			if canonical(ws.Checkout) == canonical(stringField(entry, "path")) {
				entry["open_workspace_id"] = ws.ID
				break
			}
		}
		entries = append(entries, entry)
	}
	root := filepath.FromSlash(stringField(entries[0], "path"))
	source := map[string]any{"repo_key": root + "/.git", "repo_name": filepath.Base(root), "repo_root": root, "source_checkout_path": checkout}
	for _, entry := range entries {
		if filepath.FromSlash(stringField(entry, "path")) == checkout && entry["open_workspace_id"] != nil {
			source["source_workspace_id"] = entry["open_workspace_id"]
		}
	}
	return source, entries, nil
}

// canonical returns the form of path that herdr compares: with each symlink
// resolved, and on Windows with backslashes and long names.
func canonical(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

func stringField(fields map[string]any, key string) string {
	value, _ := fields[key].(string)
	return value
}
