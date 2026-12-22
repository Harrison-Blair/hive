package harness

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Harrison-Blair/hive/internal/lib/store"
)

// piProfile is the native profile of Pi.
//
// Pi takes the model as one pattern: "provider/id" with an optional
// ":<thinking>" suffix. The pattern carries the provider, so the profile never
// passes --provider. Pi normalizes the requested level at start. For example,
// native DeepSeek maps ":medium" to null, and the supported-level clamp then
// selects ":high". The profile keeps the requested argument unchanged.
//
// Two dialogs can block the first start in a new directory:
//   - The trust dialog for project-local files. Hive reports "blocked" and does
//     not answer the dialog. The user accepts the dialog in the pane.
//   - The login dialog for a provider with no credential. Hive reports
//     "blocked" and does not answer the dialog. The user logs in in the pane.
type piProfile struct{}

func (piProfile) Kind() string { return "pi" }

func (piProfile) Args(model string, extra []string) []string {
	args := []string{}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args, extra...)
}

func (piProfile) StartTimeout() time.Duration { return 120 * time.Second }
func (piProfile) ReadyTimeout() time.Duration { return 120 * time.Second }
func (piProfile) ProcessNames() []string      { return []string{"pi"} }

// GuideArgs appends the guide to the system prompt of Pi. Each newline of the
// guide becomes the two characters \n.
func (piProfile) GuideArgs(text string) []string {
	if text == "" {
		return nil
	}
	return []string{"--append-system-prompt", startText(text)}
}

// Trust gives the trust method of Pi 1.3.0. Pi shows the project trust dialog
// only for project-local resources, for example .pi/settings.json. --approve
// trusts them for this run only and writes nothing to ~/.pi/agent/trust.json.
func (piProfile) Trust() Trust {
	return Trust{Version: "1.3.0", Args: []string{"--approve"}}
}

// inboxExtension is the Pi extension of the native message path. It listens
// on $XDG_RUNTIME_DIR/hive-pi/<pid>.sock, or on the pipe of piPipe on
// Windows. Each report is a custom message with an expandable preview, outside
// the editable prompt queue. It starts a run when Pi is idle or joins the
// current run after the tool calls.
//
//go:embed hive-inbox.ts
var inboxExtension []byte

// InboxArgs writes the hive-inbox extension to <home>/extensions when it is
// missing or different, and returns the -e argument that loads it.
func (piProfile) InboxArgs(home string) ([]string, error) {
	path := filepath.Join(home, "extensions", "hive-inbox.ts")
	if current, err := os.ReadFile(path); err != nil || !bytes.Equal(current, inboxExtension) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		// Parallel spawns can write at once: a rename never shows a partial
		// file to a starting pi.
		if err := store.AtomicWrite(path, inboxExtension); err != nil {
			return nil, err
		}
	}
	return []string{"-e", path}, nil
}

// Deliver writes text as one JSON line {"text": TEXT} to the socket of the
// hive-inbox extension of the Pi process in pane.
func (piProfile) Deliver(ctx context.Context, paneID, _, text string, logger *slog.Logger) error {
	path, err := piInbox(ctx, paneID, logger)
	if err != nil {
		return fmt.Errorf("%w: restart the agent, so pi loads the hive-inbox extension", err)
	}
	line, err := json.Marshal(struct {
		Text string `json:"text"`
	}{text})
	if err != nil {
		return err
	}
	err = writeLine(ctx, path, line)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no message pipe %s: restart the agent, so pi loads the hive-inbox extension", path)
	}
	if err != nil {
		return fmt.Errorf("write to the message socket %s: %w", path, err)
	}
	return nil
}

// piPipe returns the Windows pipe name of the hive-inbox extension in pane of
// the herdr at socket. The extension makes the same name from its environment.
func piPipe(socket, pane string) string {
	sum := sha256.Sum256([]byte(socket + "\x00" + pane))
	return `\\.\pipe\hive-pi-` + hex.EncodeToString(sum[:16])
}

// Models runs pi --list-models and returns each row of its table as
// provider/model. An exit status that is not zero and an empty table are
// errors. It drops the standard error, where pi writes its pattern warnings.
func (piProfile) Models(ctx context.Context, logger *slog.Logger) ([]string, error) {
	started := time.Now()
	args := []string{"--list-models"}
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pi", args...)
	// Only a kill at the limit gives the limit cause. A pi that ended before
	// the limit keeps its own result.
	var limited atomic.Bool
	cmd.Cancel = func() error {
		limited.Store(true)
		return cmd.Process.Kill()
	}
	// A child of pi can keep the output pipe open after the kill.
	cmd.WaitDelay = exitWait
	out, err := cmd.Output()
	var models []string
	switch {
	case limited.Load():
		err = fmt.Errorf("pi: no model list within %s", modelsTimeout)
	case err != nil:
		err = fmt.Errorf("pi --list-models: %w", err)
	default:
		if models = piTable(out); len(models) == 0 {
			err = errors.New("pi --list-models: no models")
		}
	}
	logProcess(logger, "pi", args, started, len(models), err)
	return models, err
}

// piTable returns provider/model for each table row of pi --list-models. It
// skips the header row and each line with fewer than two columns.
func piTable(out []byte) []string {
	var models []string
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 || (fields[0] == "provider" && fields[1] == "model") {
			continue
		}
		models = append(models, fields[0]+"/"+fields[1])
	}
	return models
}
