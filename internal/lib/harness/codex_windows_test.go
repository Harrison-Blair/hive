package harness

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Harrison-Blair/hive/internal/lib/ostest"
)

// npm gives codex.cmd. Hive runs the script of the package with node, so cmd
// never reads the text of a message.
func TestCodexDeliverRunsTheScriptOfAnNpmInstall(t *testing.T) {
	notes := fakeCodex(t, "Queued message", 0)
	bin := os.Getenv("PATH")
	if err := os.Remove(filepath.Join(bin, "codex.exe")); err != nil {
		t.Fatal(err)
	}
	if err := ostest.Self(bin, "node"); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(bin, "node_modules", "@openai", "codex", "bin", "codex.js")
	if err := os.MkdirAll(filepath.Dir(main), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{main: "", filepath.Join(bin, "codex.cmd"): "@exit /b 9\r\n"} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_, paneID := codexPane(t, "01a18ed7-6603-7fc1-9d78-2a5e693e23fb")
	profile, _ := Lookup("codex")
	const text = "⬢ boss: say \"hi\" & %PATH%\nnow"
	if err := profile.Deliver(deliverCtx(t), paneID, "boss", text, nil); err != nil {
		t.Fatalf("Deliver error = %v", err)
	}
	want := []string{main, "queue", "--thread", "01a18ed7-6603-7fc1-9d78-2a5e693e23fb", "--message", text}
	if got := codexArgs(t, notes); !slices.Equal(got, want) {
		t.Fatalf("node args = %q; want %q", got, want)
	}
}
