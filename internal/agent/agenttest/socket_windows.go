package agenttest

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setInboxes makes the configuration directory of the test, where each Claude
// Code process names its inbox.
func setInboxes(t testing.TB) {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
}

// claudeInbox writes the session file and the key file of the Claude Code
// process in pane. It returns the pipe and its auth line.
func claudeInbox(t testing.TB, pane Pane) (address, auth string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Each test has its own directory, so its name makes the pipe unique. The
	// uppercase letters show that the key file has the hash of the lowercase
	// name.
	address = fmt.Sprintf(`\\.\pipe\Hive-Test-Claude-%x-%d`, sha256.Sum256([]byte(dir)), pane.PID)
	token := fmt.Sprintf("token-%d", pane.PID)
	write := func(name string, value map[string]string) {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(fmt.Sprintf("%d.json", pane.PID), map[string]string{"messagingSocketPath": address})
	write(fmt.Sprintf("%d.%x.key", pane.PID, sha256.Sum256([]byte(strings.ToLower(address)))), map[string]string{"peerToken": token})
	return address, `{"type":"auth","token":"` + token + `"}` + "\n"
}

func piInbox(t testing.TB, pane Pane) string {
	t.Helper()
	sum := sha256.Sum256([]byte(os.Getenv("HERDR_SOCKET_PATH") + "\x00" + pane.ID))
	return fmt.Sprintf(`\\.\pipe\hive-pi-%x`, sum[:16])
}

// processName returns the name that herdr gives the program name: the name of
// its file, and the shell when no agent runs.
func processName(name string) string {
	if name == "" {
		return "pwsh.exe"
	}
	if strings.EqualFold(filepath.Ext(name), ".exe") {
		return name
	}
	return name + ".exe"
}
