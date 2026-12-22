package coordinator

import (
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Harrison-Blair/hive/internal/lib/ostest"
	"github.com/charmbracelet/x/ansi"
)

// fakeUpdates makes a directory with one script for each name and sets PATH
// to that directory and git alone, so no test starts a real CLI. Each script checks
// its argument "update", runs its body, and then writes the file done-NAME.
// It returns the directory of the files.
func fakeUpdates(t *testing.T, bodies map[string]string) string {
	t.Helper()
	bin, notes := t.TempDir(), t.TempDir()
	for name, body := range bodies {
		script := "#!/bin/sh\nPATH=/usr/bin:/bin\ncd '" + notes + "' || exit 90\n" +
			"[ \"$*\" = update ] || exit 91\n" + body + "\n: > done-" + name + "\n"
		if err := ostest.Script(bin, name, script); err != nil {
			t.Fatal(err)
		}
	}
	// Run asks git for the project of the directory.
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if err := ostest.Forward(bin, "git", git); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return notes
}

func runUpdates() string {
	var out strings.Builder
	NewUpdate(&out, slog.New(slog.NewTextHandler(io.Discard, nil)))()
	return ansi.Strip(out.String())
}

// C1, R1: the three updates run at the same time. Each fake waits until the
// other two have started, so updates one after the other fail.
func TestUpdatesRunInParallel(t *testing.T) {
	together := func(name string) string {
		return ": > started-" + name + "\ni=0\n" +
			"until [ -e started-claude ] && [ -e started-codex ] && [ -e started-pi ]; do\n" +
			"i=$((i+1)); [ $i -lt 100 ] || { echo alone; exit 1; }; sleep 0.05\ndone\necho noise"
	}
	fakeUpdates(t, map[string]string{"claude": together("claude"), "codex": together("codex"), "pi": together("pi")})
	want := "updating claude, codex, pi…\n✓ claude\n✓ codex\n✓ pi\n"
	if got := runUpdates(); got != want {
		t.Fatalf("output = %q; want %q", got, want)
	}
}

// C2, R3: a failed update shows its cause and the last 3 lines of its output
// that are not empty.
func TestFailedUpdateShowsTheCauseAndTheLastThreeLines(t *testing.T) {
	fakeUpdates(t, map[string]string{
		"claude": "printf 'one\\ntwo\\n\\nthree\\n  \\n  four  \\n\\n'; exit 1",
		"codex":  "echo 'curl: (6) Could not resolve host' >&2; exit 2",
		"pi":     "exit 3",
	})
	want := "updating claude, codex, pi…\n" +
		"✗ claude: update failed (exit status 1)\n    two\n    three\n    four\n" +
		"✗ codex: update failed (exit status 2)\n    curl: (6) Could not resolve host\n" +
		"✗ pi: update failed (exit status 3)\n"
	if got := runUpdates(); got != want {
		t.Fatalf("output = %q; want %q", got, want)
	}
}

// C3, R2: hive does not name a CLI that is not on PATH.
func TestUpdatesSkipAMissingCLI(t *testing.T) {
	cases := []struct {
		name      string
		installed []string
		want      string
	}{
		{"only claude", []string{"claude"}, "updating claude…\n✓ claude\n"},
		{"claude and pi", []string{"claude", "pi"}, "updating claude, pi…\n✓ claude\n✓ pi\n"},
		{"none", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bodies := map[string]string{}
			for _, name := range tc.installed {
				bodies[name] = ""
			}
			fakeUpdates(t, bodies)
			if got := runUpdates(); got != tc.want {
				t.Fatalf("output = %q; want %q", got, tc.want)
			}
		})
	}
}

// R1, R4, C5: the picker opens only after each update ended and each line is
// written, and a failed update does not stop the start of the harness.
func TestRunStartsTheHarnessAfterAFailedUpdate(t *testing.T) {
	notes := fakeUpdates(t, map[string]string{
		"claude": "sleep 0.3",
		"codex":  "",
		"pi":     ": > done-pi; echo 'Another managed Pi update is already running.'; exit 1",
	})
	var out strings.Builder
	var calls []execCall
	picked := false
	opts := launchOptions(t, t.TempDir(), t.TempDir(), func(Choice, bool) (Choice, bool, error) {
		picked = true
		for _, name := range []string{"claude", "codex", "pi"} {
			if _, err := os.Stat(filepath.Join(notes, "done-"+name)); err != nil {
				t.Errorf("the picker opened before the update of %s ended: %v", name, err)
			}
		}
		want := "updating claude, codex, pi…\n✓ claude\n✓ codex\n✗ pi: update failed (exit status 1)\n    Another managed Pi update is already running.\n"
		if got := ansi.Strip(out.String()); got != want {
			t.Errorf("output at the picker = %q; want %q", got, want)
		}
		return Choice{Harness: "pi", Model: "a/b"}, true, nil
	}, &calls)
	opts.Update = NewUpdate(&out, opts.Logger)
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if !picked || len(calls) != 1 || calls[0].binary != "pi" {
		t.Fatalf("picked %v, exec calls = %+v; want the picker and one start of pi", picked, calls)
	}
}

// C6, R7: the coordinator starts Codex with its update dialog off.
func TestRunStartsCodexWithNoUpdateDialog(t *testing.T) {
	var calls []execCall
	opts := launchOptions(t, t.TempDir(), t.TempDir(), func(Choice, bool) (Choice, bool, error) {
		return Choice{Harness: "codex", Model: "gpt-x"}, true, nil
	}, &calls)
	if err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("exec calls = %+v; want one", calls)
	}
	i := slices.Index(calls[0].args, "check_for_update_on_startup=false")
	if i < 1 || calls[0].args[i-1] != "-c" {
		t.Fatalf("arguments = %q; want -c check_for_update_on_startup=false", calls[0].args)
	}
}
