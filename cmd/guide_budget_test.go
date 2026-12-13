package cmd

import (
	"testing"

	"github.com/Harrison-Blair/hive/cmd/common"
	"github.com/Harrison-Blair/hive/internal/lib/harness"
)

// longModel is longer than each model name that hive starts today.
const longModel = "openrouter/deepseek/deepseek-v4.1-flash-thinking-preview:xhigh"

// TestGuideStartLineFitsTheBudget checks the full start line of each harness
// with the startup guide, a long model, and the inbox arguments of a long home against
// harness.MaxStartLine.
func TestGuideStartLineFitsTheBudget(t *testing.T) {
	guide := common.StartupGuide(NewRootCmd())
	// A relative home keeps the Pi extension in temporary storage without
	// counting the machine's TMPDIR on the start line.
	t.Chdir(t.TempDir())
	const home = "home/a-long-user-name/projects/a-long-project-name/worktrees/a-long-branch-name/.hive"
	for _, kind := range harness.KnownKinds() {
		profile, err := harness.Lookup(kind)
		if err != nil {
			t.Fatal(err)
		}
		inbox, err := profile.InboxArgs(home)
		if err != nil {
			t.Fatal(err)
		}
		args := harness.SpawnArgs(profile, longModel, inbox, profile.GuideArgs(guide))
		length := harness.StartLineLength(profile.Kind(), args)
		t.Logf("%s start line = %d bytes", kind, length)
		if length > harness.MaxStartLine {
			t.Errorf("%s start line = %d bytes; want at most %d", kind, length, harness.MaxStartLine)
		}
	}
}
