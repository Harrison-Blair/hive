package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testPipe = `\\.\pipe\LOCAL\cc-1234`
	// The name holds the SHA-256 of testPipe in lowercase, from sha256sum.
	testKey = "42.20789da75b85ce8c805a6474c32fe36b61f79c919e9dbb8e52f24b71e4e0335a.key"
)

// sessionDir makes a sessions directory with the session file and the key
// file of process 42. An empty text makes no file.
func sessionDir(t *testing.T, session, key string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"42.json": session, testKey: key} {
		if text == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestClaudeSessionGivesThePipeAndTheAuthLine(t *testing.T) {
	dir := sessionDir(t, `{"pid":42,"messagingSocketPath":"\\\\.\\pipe\\LOCAL\\cc-1234"}`, `{"peerToken":"s3cr3t","other":1}`)
	pipe, auth, err := claudeSession(dir, 42)
	if err != nil || pipe != testPipe || string(auth) != `{"type":"auth","token":"s3cr3t"}`+"\n" {
		t.Fatalf("claudeSession() = %q, %q, %v; want the pipe and its auth line", pipe, auth, err)
	}
}

func TestClaudeSessionFailsWithoutTheTokenInTheError(t *testing.T) {
	const session = `{"messagingSocketPath":"\\\\.\\pipe\\LOCAL\\cc-1234"}`
	cases := []struct{ name, session, key, want string }{
		{"no session file", "", `{"peerToken":"s3cr3t"}`, "has no session file"},
		{"bad session file", "{", `{"peerToken":"s3cr3t"}`, "is not valid"},
		{"no pipe", `{"pid":42}`, `{"peerToken":"s3cr3t"}`, "names no message pipe"},
		{"a file as the pipe", `{"messagingSocketPath":"C:\\out.txt"}`, `{"peerToken":"s3cr3t"}`, "names no message pipe"},
		{"a pipe of another computer", `{"messagingSocketPath":"\\\\host\\pipe\\x"}`, `{"peerToken":"s3cr3t"}`, "names no message pipe"},
		{"no key file", session, "", "has no key file"},
		{"bad key file", session, `{"peerToken":"s3cr3t"`, "has no token"},
		{"no token", session, `{"token":"s3cr3t"}`, "has no token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, auth, err := claudeSession(sessionDir(t, tc.session, tc.key), 42)
			if err == nil || !strings.Contains(err.Error(), tc.want) || auth != nil {
				t.Fatalf("claudeSession() = %q, %v; want no auth line and an error with %q", auth, err, tc.want)
			}
			if strings.Contains(err.Error(), "s3cr3t") {
				t.Fatalf("error holds the token: %v", err)
			}
		})
	}
}

// The extension makes the same name from its environment.
func TestPiPipeNamesTheHerdrAndThePane(t *testing.T) {
	// From printf 'SOCKET\0PANE' | sha256sum, the first 32 digits.
	const want = `\\.\pipe\hive-pi-6add30882920a643f214e054484c9053`
	if got := piPipe(`C:\Users\u\herdr.sock`, "w1:p2"); got != want {
		t.Fatalf("piPipe() = %q; want %q", got, want)
	}
}
