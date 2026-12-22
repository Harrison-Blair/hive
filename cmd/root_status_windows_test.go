package cmd

import (
	"bytes"
	"io"
	"os"
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/internal/lib/ostest"
)

// Bare hive runs the harness as a child on Windows and ends with its status.
// The test presses Enter until the picker started the harness. On Unix the
// harness would replace the test.
func TestBareHiveEndsWithTheStatusOfTheHarness(t *testing.T) {
	newRootTestHome(t)
	const script = "#!/bin/sh\ncase \"$1\" in\nupdate) ;;\n--list-models) echo 'provider model'; echo 'a m1' ;;\n*) exit 7 ;;\nesac\n"
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+realPath)
	for _, name := range []string{"claude", "codex", "pi"} {
		if err := ostest.Script(bin, name, script); err != nil {
			t.Fatal(err)
		}
	}
	keys, press := io.Pipe()
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer func() { _ = press.Close() }()
		// The third harness of the picker is pi.
		_, _ = press.Write([]byte("\x1b[B\x1b[B"))
		for {
			select {
			case <-done:
				return
			case <-time.After(300 * time.Millisecond):
				_, _ = press.Write([]byte("\r"))
			}
		}
	}()
	var stdout, stderr bytes.Buffer
	if status := executeWithStreams(nil, keys, &stdout, &stderr); status != 7 {
		t.Fatalf("status = %d; want 7; stdout %q, stderr %q", status, stdout.String(), stderr.String())
	}
}
