package spawn

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/lib/output"
)

func gitOut(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// caller adds the caller workspace with the record boss in its root pane.
func caller(t *testing.T, fake *agenttest.Herdr, home string, options *Options) agenttest.Workspace {
	t.Helper()
	ws, pane := fake.AddWorkspace("mine", "", false)
	if err := agent.Save(home, agent.Record{Name: "boss", Pane: pane.ID}); err != nil {
		t.Fatal(err)
	}
	options.CallerPane = pane.ID
	return *ws
}

func paneOf(t *testing.T, fake *agenttest.Herdr, home, name string) (agent.Record, agenttest.Pane) {
	t.Helper()
	record, err := agent.Load(home, name)
	if err != nil {
		t.Fatal(err)
	}
	pane, ok := fake.Pane(record.Pane)
	if !ok {
		t.Fatalf("pane %s of %s not found", record.Pane, name)
	}
	return record, pane
}

func TestSpawnBranchMakesTheCheckoutAndAGroupedWorkspace(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	repo := agenttest.GitRepo(t)
	options := base("kid")
	callerWS := caller(t, fake, home, &options)
	options.Cwd, options.Branch = repo, "feat/x"

	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	record, pane := paneOf(t, fake, home, "kid")
	path := record.Worktree
	if !strings.HasPrefix(path, filepath.Join(home, "worktrees")+string(filepath.Separator)) || record.Cwd != path {
		t.Fatalf("record = %+v; want cwd and worktree below %s/worktrees", record, home)
	}
	if got := gitOut(t, "-C", path, "branch", "--show-current"); got != "feat/x" {
		t.Fatalf("branch of %s = %s; want feat/x", path, got)
	}
	if got, want := gitOut(t, "-C", path, "rev-parse", "HEAD"), gitOut(t, "-C", repo, "rev-parse", "HEAD"); got != want {
		t.Fatalf("HEAD = %s; want the current commit %s", got, want)
	}
	creates := fake.Requests("workspace.create")
	if len(creates) != 0 {
		t.Fatalf("workspace.create = %+v; want branch placement through worktree.open", creates)
	}
	opens := fake.Requests("worktree.open")
	if len(opens) != 2 || opens[0].Params["cwd"] != repo || opens[0].Params["path"] != repo || opens[1].Params["cwd"] != repo || opens[1].Params["path"] != path {
		t.Fatalf("worktree.open = %+v; want parent then linked checkout from repo parent", opens)
	}
	if pane.WorkspaceID == callerWS.ID {
		t.Fatalf("pane = %+v; want the branch workspace separate from caller workspace %s", pane, callerWS.ID)
	}
	if !hasEffect(envelope, output.Effect{Resource: "worktree", Path: path, Action: "created"}) {
		t.Fatalf("effects = %+v; want worktree created %s", envelope.Effects, path)
	}
}

// TestSpawnBranchSharesTheCheckoutAndItsWorkspace proves that a second agent
// on the branch gets a tab in the workspace of the first one, and that both
// agents stay.
func TestSpawnBranchSharesTheCheckoutAndItsWorkspace(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	repo := agenttest.GitRepo(t)
	for _, name := range []string{"one", "two"} {
		options := base(name)
		options.Cwd, options.Branch = repo, "feat"
		if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
			t.Fatalf("spawn %s = %+v", name, envelope)
		}
	}
	oneRecord, one := paneOf(t, fake, home, "one")
	twoRecord, two := paneOf(t, fake, home, "two")
	if got := len(fake.Requests("workspace.create")); got != 0 {
		t.Fatalf("workspace.create calls = %d; want 0", got)
	}
	tabs := fake.Requests("tab.create")
	if len(tabs) != 2 || tabs[1].Params["workspace_id"] != one.WorkspaceID || tabs[1].Params["cwd"] != oneRecord.Worktree {
		t.Fatalf("tab.create = %+v; want two agent tabs in %s with cwd %s", tabs, one.WorkspaceID, oneRecord.Worktree)
	}
	if two.WorkspaceID != one.WorkspaceID || one.ID == two.ID || twoRecord.Worktree != oneRecord.Worktree {
		t.Fatalf("panes %+v and %+v; want two panes of one workspace on one checkout", one, two)
	}
	if one.Kind == "" || two.Kind == "" {
		t.Fatalf("agents = %q, %q; want both running", one.Kind, two.Kind)
	}
}

func TestSpawnBranchUsesTheOpenWorkspaceOfAnExistingCheckout(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	repo := agenttest.GitRepo(t)
	fake.AddWorkspace("other", agenttest.GitRepo(t), false)
	userWS, _ := fake.AddWorkspace("my label", repo, false)
	options := base("kid")
	caller(t, fake, home, &options)
	options.Cwd, options.Branch = repo, "main"

	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	if got := len(fake.Requests("workspace.create")); got != 0 {
		t.Fatalf("workspace.create calls = %d; want 0", got)
	}
	tabs := fake.Requests("tab.create")
	if len(tabs) != 1 || tabs[0].Params["workspace_id"] != userWS.ID || tabs[0].Params["cwd"] != repo {
		t.Fatalf("tab.create = %+v; want a tab in %s with cwd %s", tabs, userWS.ID, repo)
	}
	if record, _ := paneOf(t, fake, home, "kid"); record.Worktree != repo || record.Cwd != repo {
		t.Fatalf("record = %+v; want worktree and cwd %s", record, repo)
	}
	for _, ws := range fake.Workspaces() {
		if ws.ID == userWS.ID && ws.Label != "my label" {
			t.Fatalf("label = %q; want it unchanged", ws.Label)
		}
	}
	for _, effect := range envelope.Effects {
		if effect.Resource == "worktree" {
			t.Fatalf("effects = %+v; want no worktree effect", envelope.Effects)
		}
	}
}

func TestSpawnBranchFailureStartsNothing(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	repo := agenttest.GitRepo(t)
	options := base("kid")
	options.Cwd, options.Branch, options.Base = repo, "main", "main"
	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "worktree" || !strings.Contains(errorText(envelope), "--base") {
		t.Fatalf("envelope = %+v; want a failed worktree phase about --base", envelope)
	}
	for _, method := range []string{"workspace.create", "tab.create", "agent.start"} {
		if got := len(fake.Requests(method)); got != 0 {
			t.Fatalf("%s calls = %d; want 0", method, got)
		}
	}
}

func TestSpawnBranchStartsAtTheBase(t *testing.T) {
	agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	repo := agenttest.GitRepo(t)
	first := gitOut(t, "-C", repo, "rev-parse", "HEAD")
	gitOut(t, "-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "two")
	options := base("kid")
	options.Cwd, options.Branch, options.Base = repo, "feat", first
	if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	record, err := agent.Load(home, "kid")
	if err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, "-C", record.Worktree, "rev-parse", "HEAD"); got != first {
		t.Fatalf("HEAD = %s; want the base %s", got, first)
	}
}

// TestSpawnDirectoryJoinsTheWorkspaceOfALiveAgent proves that the first agent
// of a directory outside Git gets a tab in the workspace of its caller, that a
// later agent of that directory with another caller shares that workspace,
// and that a gone agent does not hold it.
func TestSpawnDirectoryJoinsTheWorkspaceOfALiveAgent(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	dir := t.TempDir()
	var firstCaller agenttest.Workspace
	for i, name := range []string{"one", "two"} {
		options := base(name)
		callerWS := caller(t, fake, home, &options)
		if i == 0 {
			firstCaller = callerWS
		}
		options.Directory = dir
		if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
			t.Fatalf("spawn %s = %+v", name, envelope)
		}
	}
	oneRecord, one := paneOf(t, fake, home, "one")
	_, two := paneOf(t, fake, home, "two")
	if one.WorkspaceID != firstCaller.ID || two.WorkspaceID != firstCaller.ID || oneRecord.Cwd != dir || oneRecord.Worktree != "" {
		t.Fatalf("panes %+v, %+v, record %+v; want both in the workspace %s of the first caller, cwd %s, and no worktree", one, two, oneRecord, firstCaller.ID, dir)
	}
	if creates := fake.Requests("workspace.create"); len(creates) != 0 {
		t.Fatalf("workspace.create = %+v; want none while a caller has a pane", creates)
	}
	fake.ClosePane(one.ID)
	fake.ClosePane(two.ID)
	options := base("three")
	options.Directory = dir
	if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
		t.Fatalf("spawn three = %+v", envelope)
	}
	if creates := fake.Requests("workspace.create"); len(creates) != 1 || creates[0].Params["cwd"] != dir {
		t.Fatalf("workspace.create = %+v; want one with cwd %s for a caller with no pane once the agents are gone", creates, dir)
	}
}

// callerOutsideHive adds a workspace with a shell pane that has no hive
// record, as the pane of a session that USER started without hive, and sets
// it as the caller pane.
func callerOutsideHive(fake *agenttest.Herdr, options *Options) agenttest.Workspace {
	ws, pane := fake.AddWorkspace("caller", "", false)
	options.CallerPane = pane.ID
	return *ws
}

// workspaceIDs returns the IDs of the workspaces of the fake, in order.
func workspaceIDs(fake *agenttest.Herdr) []string {
	var ids []string
	for _, ws := range fake.Workspaces() {
		ids = append(ids, ws.ID)
	}
	return ids
}

// directoryInCaller checks that the agent kid got a new tab in the caller
// workspace with its shell in dir, and that the workspaces are still before.
func directoryInCaller(t *testing.T, fake *agenttest.Herdr, home, dir string, callerWS agenttest.Workspace, before []string, envelope output.Envelope) {
	t.Helper()
	if envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	if creates := fake.Requests("workspace.create"); len(creates) != 0 {
		t.Fatalf("workspace.create = %+v; want none", creates)
	}
	if opens := fake.Requests("worktree.open"); len(opens) != 0 {
		t.Fatalf("worktree.open = %+v; want none", opens)
	}
	tabs := fake.Requests("tab.create")
	if len(tabs) != 1 || tabs[0].Params["workspace_id"] != callerWS.ID || tabs[0].Params["cwd"] != dir || tabs[0].Params["label"] != "kid" {
		t.Fatalf("tab.create = %+v; want one tab kid in %s with cwd %s", tabs, callerWS.ID, dir)
	}
	if got := workspaceIDs(fake); !slices.Equal(got, before) {
		t.Fatalf("workspaces = %q; want them unchanged: %q", got, before)
	}
	record, pane := paneOf(t, fake, home, "kid")
	if pane.WorkspaceID != callerWS.ID || pane.Cwd != dir {
		t.Fatalf("pane = %+v; want workspace %s and cwd %s", pane, callerWS.ID, dir)
	}
	if record.Cwd != dir || record.Worktree != "" {
		t.Fatalf("record = %+v; want cwd %s and no worktree", record, dir)
	}
	var effects []output.Effect
	for _, effect := range envelope.Effects {
		if effect.Resource != "directory" {
			effects = append(effects, effect)
		}
	}
	want := []output.Effect{
		{Resource: "tab", Path: pane.TabID, Action: "created"},
		{Resource: "agent", Path: pane.ID, Action: "started"},
		{Resource: "record", Path: "agents/kid.json", Action: "written"},
		{Resource: "agent", Path: pane.ID, Action: "prompted"},
	}
	if !slices.Equal(effects, want) {
		t.Fatalf("effects = %+v; want the scratch place and then %+v", envelope.Effects, want)
	}
	if slices.Contains(fake.Methods(), "tab.rename") {
		t.Fatalf("requests = %q; want no tab.rename for a tab that tab.create labels", fake.Methods())
	}
}

// TestSpawnDirectoryOpensATabInTheWorkspaceOfTheCaller proves case 1 of the
// plan: with no workspace on D and a caller pane that has no hive record, the
// agent is a tab of the caller workspace with its shell in D, and the record
// has no parent. An unrelated workspace comes before the caller workspace, so
// a tab in the first workspace is wrong.
func TestSpawnDirectoryOpensATabInTheWorkspaceOfTheCaller(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	dir := t.TempDir()
	fake.AddWorkspace("other project", t.TempDir(), false)
	options := base("kid")
	callerWS := callerOutsideHive(fake, &options)
	options.Directory = dir
	before := workspaceIDs(fake)
	envelope := spawnRun(t, home, options)
	directoryInCaller(t, fake, home, dir, callerWS, before, envelope)
	if record, _ := paneOf(t, fake, home, "kid"); record.Parent != "" {
		t.Fatalf("parent = %q; want none for a caller pane with no record", record.Parent)
	}
}

// TestSpawnDirectoryOpensATabForACheckoutWithNoWorkspace proves case 3 of
// the plan: D is a checkout with no open workspace, and the agent is a tab of
// the caller workspace, with no worktree.open. An unrelated workspace comes
// before the caller workspace.
func TestSpawnDirectoryOpensATabForACheckoutWithNoWorkspace(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	repo := agenttest.GitRepo(t)
	fake.AddWorkspace("other project", t.TempDir(), false)
	options := base("kid")
	callerWS := caller(t, fake, home, &options)
	options.Directory = repo
	before := workspaceIDs(fake)
	envelope := spawnRun(t, home, options)
	directoryInCaller(t, fake, home, repo, callerWS, before, envelope)
	if record, _ := paneOf(t, fake, home, "kid"); record.Parent != "boss" {
		t.Fatalf("parent = %q; want boss", record.Parent)
	}
}

// TestSpawnDirectoryFailsForAnUnknownCallerPane proves case 4 of the plan:
// with no workspace on D and a caller pane that herdr does not know, spawn
// fails and starts nothing.
func TestSpawnDirectoryFailsForAnUnknownCallerPane(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	options := base("kid")
	options.CallerPane = "w9:p9"
	options.Directory = t.TempDir()
	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "caller" || !strings.Contains(errorText(envelope), "w9:p9") {
		t.Fatalf("envelope = %+v; want failed in phase caller that names w9:p9", envelope)
	}
	for _, method := range []string{"workspace.create", "tab.create", "agent.start"} {
		if got := len(fake.Requests(method)); got != 0 {
			t.Fatalf("%s calls = %d; want 0", method, got)
		}
	}
	if _, err := agent.Load(home, "kid"); err == nil {
		t.Fatal("record of kid exists; want none")
	}
}

// TestSpawnDirectoryIgnoresTheOpenWorkspaceOfAnotherCheckout proves case 3
// for a linked checkout: herdr lists the open workspace of the main checkout
// beside the linked checkout D, which has no workspace, so the agent is a tab
// of the caller workspace and not of the main checkout.
func TestSpawnDirectoryIgnoresTheOpenWorkspaceOfAnotherCheckout(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	repo := agenttest.GitRepo(t)
	linked := filepath.Join(t.TempDir(), "linked")
	gitOut(t, "-C", repo, "worktree", "add", "-q", "-b", "linked", linked)
	fake.AddWorkspace("main checkout", repo, false)
	options := base("kid")
	callerWS := callerOutsideHive(fake, &options)
	options.Directory = linked
	before := workspaceIDs(fake)
	envelope := spawnRun(t, home, options)
	directoryInCaller(t, fake, home, linked, callerWS, before, envelope)
}

// TestSpawnDirectoryUsesTheWorkspaceOfDBeforeTheCaller proves case 2 of the
// plan and R1 before R2: a reviewer that its coordinator starts in the
// checkout of its builder joins the workspace of the builder, also when the
// caller pane is unknown to herdr, because hive looks up the caller only for
// a D with no workspace. Each subtest has one signal of the builder workspace:
// the workspace that herdr has open on the checkout, with no shell in D, or a
// pane with its shell in D in a workspace that is not open on the checkout.
// An unrelated workspace comes first, so the first workspace is wrong. Each
// setup gets a new repository and returns D, the builder workspace, and the
// caller pane.
func TestSpawnDirectoryUsesTheWorkspaceOfDBeforeTheCaller(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(t *testing.T, fake *agenttest.Herdr, repo string) (string, string, string)
	}{
		{"checkout open as a workspace", func(t *testing.T, fake *agenttest.Herdr, dir string) (string, string, string) {
			// The builder ran cd src: herdr still has the workspace open on
			// the checkout, and no shell is at its root.
			src := filepath.Join(dir, "src")
			if err := os.Mkdir(src, 0o755); err != nil {
				t.Fatal(err)
			}
			builderWS, root := fake.AddWorkspace("builder", dir, false)
			fake.AddPane(builderWS.ID, src)
			fake.ClosePane(root.ID)
			_, coordinator := fake.AddWorkspace("coordinator", "", false)
			return dir, builderWS.ID, coordinator.ID
		}},
		{"linked checkout open as a workspace after the main checkout", func(t *testing.T, fake *agenttest.Herdr, repo string) (string, string, string) {
			// spawn --branch opened the main checkout and the linked checkout
			// of the builder, and the builder ran cd src. worktree.list gives
			// the main checkout first.
			linked := filepath.Join(t.TempDir(), "linked")
			gitOut(t, "-C", repo, "worktree", "add", "-q", "-b", "linked", linked)
			src := filepath.Join(linked, "src")
			if err := os.Mkdir(src, 0o755); err != nil {
				t.Fatal(err)
			}
			fake.AddWorkspace("main checkout", repo, false)
			builderWS, root := fake.AddWorkspace("builder", linked, true)
			fake.AddPane(builderWS.ID, src)
			fake.ClosePane(root.ID)
			_, coordinator := fake.AddWorkspace("coordinator", "", false)
			return linked, builderWS.ID, coordinator.ID
		}},
		{"linked checkout open as a workspace and a coordinator shell in D", func(t *testing.T, fake *agenttest.Herdr, repo string) (string, string, string) {
			// The builder works in D/src. A shell in the coordinator workspace
			// ran cd D to read the checkout. The open workspace of the
			// checkout wins over that shell.
			linked := filepath.Join(t.TempDir(), "linked")
			gitOut(t, "-C", repo, "worktree", "add", "-q", "-b", "linked", linked)
			src := filepath.Join(linked, "src")
			if err := os.Mkdir(src, 0o755); err != nil {
				t.Fatal(err)
			}
			coordinatorWS, coordinator := fake.AddWorkspace("coordinator", "", false)
			fake.AddPane(coordinatorWS.ID, linked)
			builderWS, root := fake.AddWorkspace("builder", linked, true)
			fake.AddPane(builderWS.ID, src)
			fake.ClosePane(root.ID)
			return linked, builderWS.ID, coordinator.ID
		}},
		{"pane with its shell in D", func(t *testing.T, fake *agenttest.Herdr, dir string) (string, string, string) {
			builderWS, _ := fake.AddWorkspace("builder", "", false)
			fake.AddPane(builderWS.ID, dir)
			return dir, builderWS.ID, "w9:p9"
		}},
		{"two workspaces with a shell in D", func(t *testing.T, fake *agenttest.Herdr, dir string) (string, string, string) {
			// The first pane of pane.list whose shell is in D wins.
			builderWS, _ := fake.AddWorkspace("builder", "", false)
			fake.AddPane(builderWS.ID, dir)
			laterWS, _ := fake.AddWorkspace("later", "", false)
			fake.AddPane(laterWS.ID, dir)
			return dir, builderWS.ID, "w9:p9"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := agenttest.NewHerdr(t)
			home := agenttest.Home(t)
			repo := agenttest.GitRepo(t)
			fake.AddWorkspace("other project", t.TempDir(), false)
			dir, builderWS, callerPane := test.setup(t, fake, repo)
			options := base("kid")
			options.CallerPane, options.Directory = callerPane, dir
			if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
				t.Fatalf("envelope = %+v", envelope)
			}
			if creates := fake.Requests("workspace.create"); len(creates) != 0 {
				t.Fatalf("workspace.create = %+v; want none", creates)
			}
			tabs := fake.Requests("tab.create")
			if len(tabs) != 1 || tabs[0].Params["workspace_id"] != builderWS || tabs[0].Params["cwd"] != dir || tabs[0].Params["label"] != "kid" {
				t.Fatalf("tab.create = %+v; want a tab kid in the builder workspace %s", tabs, builderWS)
			}
			if gets := fake.Requests("pane.get"); len(gets) != 0 {
				t.Fatalf("pane.get = %+v; want no caller lookup", gets)
			}
		})
	}
}

// TestSpawnDirectoryFailsWhenHerdrCannotListTheWorkspaces proves that spawn
// fails in phase workspace and starts nothing when herdr cannot tell whether
// D has a workspace, for example when the connection to herdr breaks, so the
// agent does not open in the caller workspace while D has one.
func TestSpawnDirectoryFailsWhenHerdrCannotListTheWorkspaces(t *testing.T) {
	for _, test := range []struct{ method, code, message, want string }{
		{"worktree.list", "worktree_list_failed", "git failed", "worktree list"},
		{"pane.list", "internal_error", "list failed", "pane list"},
	} {
		t.Run(test.method, func(t *testing.T) {
			fake := agenttest.NewHerdr(t)
			home := agenttest.Home(t)
			repo := agenttest.GitRepo(t)
			options := base("kid")
			callerOutsideHive(fake, &options)
			options.Directory = repo
			fake.Fail(test.method, test.code, test.message)
			envelope := spawnRun(t, home, options)
			if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "workspace" || !strings.Contains(errorText(envelope), test.want) || !strings.Contains(errorText(envelope), test.message) {
				t.Fatalf("envelope = %+v; want failed in phase workspace with %q and %q", envelope, test.want, test.message)
			}
			for _, method := range []string{"pane.get", "workspace.create", "tab.create", "agent.start"} {
				if got := len(fake.Requests(method)); got != 0 {
					t.Fatalf("%s calls = %d; want 0", method, got)
				}
			}
			if _, err := agent.Load(home, "kid"); err == nil {
				t.Fatal("record of kid exists; want none")
			}
		})
	}
}

// TestSpawnDirectoryLogsEachHerdrRequest proves that a --directory spawn logs
// each herdr request that it makes, for a tab in the workspace of D and for a
// tab in the workspace of the caller, so hive logs shows the placement.
func TestSpawnDirectoryLogsEachHerdrRequest(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(t *testing.T, fake *agenttest.Herdr, options *Options)
	}{
		{"tab in the workspace of D", func(t *testing.T, fake *agenttest.Herdr, options *Options) {
			dir := t.TempDir()
			fake.AddWorkspace("builder", dir, false)
			options.Directory = dir
		}},
		{"tab in the workspace of the caller", func(t *testing.T, fake *agenttest.Herdr, options *Options) {
			callerOutsideHive(fake, options)
			options.Directory = t.TempDir()
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := agenttest.NewHerdr(t)
			home := agenttest.Home(t)
			log := agenttest.NewLog(t)
			options := base("kid")
			options.Logger = log.Logger
			test.setup(t, fake, &options)
			if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
				t.Fatalf("envelope = %+v", envelope)
			}
			// The fake answers ping without a record of the request.
			var logged []string
			for line := range strings.SplitSeq(log.Text(), "\n") {
				var event map[string]any
				if json.Unmarshal([]byte(line), &event) == nil && event["msg"] == "herdr request" && event["method"] != "ping" {
					method, _ := event["method"].(string)
					logged = append(logged, method)
				}
			}
			received := fake.Methods()
			slices.Sort(logged)
			slices.Sort(received)
			if !slices.Equal(logged, received) || !slices.Contains(logged, "tab.create") {
				t.Fatalf("logged herdr requests = %q; want each request that herdr got: %q", logged, received)
			}
		})
	}
}

func TestSpawnDirectoryUsesTheOpenWorkspaceOfACheckout(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	repo := agenttest.GitRepo(t)
	userWS, _ := fake.AddWorkspace("mine", repo, false)
	options := base("kid")
	options.Directory = repo
	if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	tabs := fake.Requests("tab.create")
	if len(tabs) != 1 || tabs[0].Params["workspace_id"] != userWS.ID || tabs[0].Params["cwd"] != repo {
		t.Fatalf("tab.create = %+v; want a tab in %s", tabs, userWS.ID)
	}
}

func TestSpawnDirectoryResolvesARelativePathFromTheCaller(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	parent := t.TempDir()
	dir := filepath.Join(parent, "sub")
	gitOut(t, "init", "-q", dir)
	options := base("kid")
	options.Cwd, options.Directory = parent, "sub"
	if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	if creates := fake.Requests("workspace.create"); len(creates) != 1 || creates[0].Params["cwd"] != dir {
		t.Fatalf("workspace.create = %+v; want cwd %s", creates, dir)
	}
	if !slices.Contains(fake.Methods(), "agent.start") {
		t.Fatal("no agent.start")
	}
}

// TestSpawnBranchReportsTheCheckoutThatAFailedHookLeft proves that a spawn
// whose git worktree add fails after it made the checkout fails in phase
// worktree, starts no agent, and reports the branch and the checkout.
func TestSpawnBranchReportsTheCheckoutThatAFailedHookLeft(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	repo := agenttest.GitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "post-checkout"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	options := base("kid")
	caller(t, fake, home, &options)
	options.Cwd, options.Branch = repo, "feat"

	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "worktree" {
		t.Fatalf("envelope = %+v; want failed in phase worktree", envelope)
	}
	path := gitOut(t, "-C", repo, "worktree", "list", "--porcelain")
	if !strings.Contains(path, "branch refs/heads/feat") {
		t.Fatalf("worktree list = %s; want the checkout of feat", path)
	}
	if !hasEffect(envelope, output.Effect{Resource: "branch", Path: "feat", Action: "created"}) || len(envelope.Effects) != 3 || envelope.Effects[2].Resource != "worktree" || envelope.Effects[2].Action != "created" {
		t.Fatalf("effects = %+v; want branch created feat and worktree created", envelope.Effects)
	}
	if got := len(fake.Requests("agent.start")); got != 0 {
		t.Fatalf("agent.start calls = %d; want 0", got)
	}
}

func TestSpawnBranchFromLinkedCheckoutUsesParentSource(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home, repo := agenttest.Home(t), agenttest.GitRepo(t)
	linked := filepath.Join(t.TempDir(), "linked")
	gitOut(t, "-C", repo, "worktree", "add", "-b", "linked", linked)
	options := base("kid")
	options.Cwd, options.Branch = linked, "child"
	if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	opens := fake.Requests("worktree.open")
	if len(opens) != 2 {
		t.Fatalf("opens = %+v; want parent and child", opens)
	}
	for _, request := range opens {
		if request.Params["cwd"] != repo {
			t.Fatalf("request = %+v; want parent cwd %s", request, repo)
		}
	}
}

func TestSpawnBranchAdoptsPlainWorkspaceAndPreservesItsPane(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home, repo := agenttest.Home(t), agenttest.GitRepo(t)
	linked := filepath.Join(t.TempDir(), "linked")
	gitOut(t, "-C", repo, "worktree", "add", "-b", "linked", linked)
	ws, original := fake.AddWorkspace("personal", linked, true)
	ws.NoMetadata = true
	fake.StartAgent(original.ID, "existing", "pi", "working")
	options := base("kid")
	options.Cwd, options.Branch = repo, "linked"
	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	_, pane := paneOf(t, fake, home, "kid")
	if pane.WorkspaceID != ws.ID || pane.ID == original.ID {
		t.Fatalf("pane = %+v; want new tab of %s", pane, ws.ID)
	}
	for _, got := range fake.Workspaces() {
		if got.ID == ws.ID && (got.NoMetadata || !got.Linked || got.Label != "personal") {
			t.Fatalf("workspace = %+v; want linked metadata and preserved label", got)
		}
	}
	if got, ok := fake.Pane(original.ID); !ok || got.Kind != "pi" || got.Name != "existing" {
		t.Fatalf("existing pane = %+v, %v", got, ok)
	}
}

func TestSpawnBranchOpenFailureKeepsCheckoutAndStartsNothing(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home, repo := agenttest.Home(t), agenttest.GitRepo(t)
	fake.Fail("worktree.open", "worktree_list_failed", "open failed")
	options := base("kid")
	options.Cwd, options.Branch = repo, "feat"
	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "workspace" || !strings.Contains(errorText(envelope), "open failed") {
		t.Fatalf("envelope = %+v", envelope)
	}
	if len(fake.Requests("agent.start")) != 0 || len(envelope.Effects) != 3 || envelope.Effects[2].Resource != "worktree" {
		t.Fatalf("effects = %+v, starts = %+v; want retained branch and checkout, no start", envelope.Effects, fake.Requests("agent.start"))
	}
}

func TestSpawnBranchTargetOpenFailureReportsParentAndCheckout(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home, repo := agenttest.Home(t), agenttest.GitRepo(t)
	opens := 0
	fake.Before("worktree.open", func() {
		opens++
		if opens == 2 {
			fake.Fail("worktree.open", "worktree_list_failed", "target failed")
		}
	})
	options := base("kid")
	options.Cwd, options.Branch = repo, "feat"
	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "workspace" || !strings.Contains(errorText(envelope), "target failed") {
		t.Fatalf("envelope = %+v", envelope)
	}
	workspaces := fake.Workspaces()
	if len(workspaces) != 1 || workspaces[0].Checkout != repo || !hasEffect(envelope, output.Effect{Resource: "workspace", Path: workspaces[0].ID, Action: "created"}) {
		t.Fatalf("workspaces = %+v, effects = %+v; want retained parent workspace", workspaces, envelope.Effects)
	}
	if len(fake.Requests("agent.start")) != 0 || len(fake.Requests("pane.close")) != 0 {
		t.Fatal("target failure must start and close no panes")
	}
}

func TestSpawnBranchTabFailurePreservesInitialPane(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home, repo := agenttest.Home(t), agenttest.GitRepo(t)
	fake.Fail("tab.create", "workspace_not_found", "tab failed")
	options := base("kid")
	options.Cwd, options.Branch = repo, "feat"
	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "tab" || !strings.Contains(errorText(envelope), "tab failed") {
		t.Fatalf("envelope = %+v", envelope)
	}
	if len(fake.Workspaces()) != 2 || len(fake.Requests("pane.close")) != 0 || len(fake.Requests("agent.start")) != 0 {
		t.Fatal("tab failure must preserve both workspaces and their initial panes, and start no agent")
	}
}

func TestSpawnBranchInitialPaneCloseFailureReportsBothTabs(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home, repo := agenttest.Home(t), agenttest.GitRepo(t)
	fake.Fail("pane.close", "pane_not_found", "close failed")
	options := base("kid")
	options.Cwd, options.Branch = repo, "feat"
	envelope := spawnRun(t, home, options)
	if envelope.Outcome != output.OutcomeFailed || envelope.Phase != "pane" || !strings.Contains(errorText(envelope), "close failed") {
		t.Fatalf("envelope = %+v", envelope)
	}
	tabs := fake.Requests("tab.create")
	if len(tabs) != 1 || len(fake.Requests("agent.start")) != 0 {
		t.Fatal("close failure must keep the new tab and start no agent")
	}
	for _, effect := range envelope.Effects {
		if effect.Resource == "pane" && effect.Action == "closed" {
			t.Fatalf("effects = %+v; failed close must not be reported as closed", envelope.Effects)
		}
	}
}
