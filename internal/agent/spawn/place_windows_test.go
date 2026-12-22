package spawn

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Harrison-Blair/hive/internal/agent/agenttest"
	"github.com/Harrison-Blair/hive/internal/lib/output"
)

// A path such as \src starts at the root of the drive, also when the directory
// of the caller has the same path below it.
func TestSpawnDirectoryOfTheDriveRoot(t *testing.T) {
	fake := agenttest.NewHerdr(t)
	home := agenttest.Home(t)
	cwd, dir := t.TempDir(), t.TempDir()
	rooted := dir[len(filepath.VolumeName(dir)):]
	if err := os.MkdirAll(filepath.Join(cwd, rooted), 0o755); err != nil {
		t.Fatal(err)
	}
	options := base("kid")
	options.Cwd, options.Directory = cwd, rooted
	if envelope := spawnRun(t, home, options); envelope.Outcome != output.OutcomeOK {
		t.Fatalf("envelope = %+v", envelope)
	}
	if creates := fake.Requests("workspace.create"); len(creates) != 1 || creates[0].Params["cwd"] != dir {
		t.Fatalf("workspace.create = %+v; want cwd %s", creates, dir)
	}
}
