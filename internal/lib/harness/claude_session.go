package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// claudeSession reads the inbox of the Claude Code process pid from its
// sessions directory: the pipe name, and the auth line for it with its
// newline. Claude Code 2.1.356 writes <pid>.json with messagingSocketPath,
// and beside it <pid>.<SHA-256 of that path in lowercase>.key with peerToken.
// No error holds data of the key file.
func claudeSession(dir string, pid int) (pipe string, auth []byte, err error) {
	id := strconv.Itoa(pid)
	path := filepath.Join(dir, id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, fmt.Errorf("claude process %d has no session file: %w", pid, err)
	}
	var session struct {
		Pipe string `json:"messagingSocketPath"`
	}
	if err := json.Unmarshal(data, &session); err != nil {
		return "", nil, fmt.Errorf("the claude session file %s is not valid", path)
	}
	// Any other path would make hive write the token to a file or a server.
	if !strings.HasPrefix(session.Pipe, `\\.\pipe\`) {
		return "", nil, fmt.Errorf("the claude session file %s names no message pipe", path)
	}
	sum := sha256.Sum256([]byte(strings.ToLower(session.Pipe)))
	path = filepath.Join(dir, id+"."+hex.EncodeToString(sum[:])+".key")
	data, err = os.ReadFile(path)
	if err != nil {
		return "", nil, fmt.Errorf("claude process %d has no key file: %w", pid, err)
	}
	var key struct {
		Token string `json:"peerToken"`
	}
	if json.Unmarshal(data, &key) != nil || key.Token == "" {
		return "", nil, errors.New("the claude key file " + path + " has no token")
	}
	auth, err = json.Marshal(struct {
		Type  string `json:"type"`
		Token string `json:"token"`
	}{"auth", key.Token})
	return session.Pipe, append(auth, '\n'), err
}
