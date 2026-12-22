package remove

import (
	"io"
	"os/exec"
	"sync"
	"testing"
)

// holdDirectory lets git delete the files in the directory at path, but not
// the directory, until release or the end of the test: a process has it as
// its working directory.
func holdDirectory(t *testing.T, path string) (release func()) {
	t.Helper()
	command := exec.Command("cmd.exe")
	command.Dir = path
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	release = sync.OnceFunc(func() {
		_ = stdin.Close()
		_ = command.Process.Kill()
		_ = command.Wait()
	})
	t.Cleanup(release)
	// The first output shows that the process runs in the directory.
	if _, err := io.ReadFull(stdout, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	return release
}
