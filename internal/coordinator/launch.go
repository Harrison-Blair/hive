package coordinator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Harrison-Blair/hive/internal/agent"
	"github.com/Harrison-Blair/hive/internal/guide"
	"github.com/Harrison-Blair/hive/internal/lib/harness"
	"github.com/Harrison-Blair/hive/internal/lib/herdr"
	hivelog "github.com/Harrison-Blair/hive/internal/lib/log"
	"github.com/Harrison-Blair/hive/internal/worktree"
)

// Name is the agent name of the coordinator record when the start directory
// gives no name. In directory DIR the name is DIR-coordinator.
const Name = "coordinator"

// ExitError reports that the harness ran and ended with a status other than
// zero. Only Windows gives it, where hive waits for the harness.
type ExitError struct{ Status int }

func (e *ExitError) Error() string { return fmt.Sprintf("the harness exited with status %d", e.Status) }

// Options holds the inputs of one bare hive run.
type Options struct {
	// Home is the resolved hive home.
	Home string
	// Dir is the working directory of the hive process. The harness runs in
	// it.
	Dir string
	// Name is the agent name of the coordinator record. ResolveName gives it.
	Name string
	// Pane is the herdr pane ID of this process (HERDR_PANE_ID).
	Pane string
	// Update updates the installed harness CLIs. Run waits for it before the
	// picker. NewUpdate gives the production value.
	Update func()
	// Pick shows the picker with the last choice. ok is false when the user
	// quits.
	Pick func(last Choice, hasLast bool) (choice Choice, ok bool, err error)
	// Exec runs the harness in place of this process, in dir and with the
	// environment env. ExecHarness is the production value.
	Exec func(dir, binary string, args, env []string) error
	// Guide is the hive guide. The harness gets it in its system prompt.
	Guide  string
	Now    func() time.Time
	Logger *slog.Logger
}

// Main runs bare hive with home, the updates on out, the picker on in and
// out, the pane of HERDR_PANE_ID, and the real exec. The harness runs in dir
// and gets guideText in its system prompt.
func Main(home, dir, guideText string, in io.Reader, out io.Writer) error {
	requestID, err := hivelog.NewRequestID()
	if err != nil {
		return err
	}
	defer hivelog.SetRequestID(requestID)()
	logger, err := hivelog.Open(home, "cli")
	if err != nil {
		return err
	}
	pane := os.Getenv("HERDR_PANE_ID")
	name, err := ResolveName(home, dir, pane, logger.With("command", "hive"))
	if err != nil {
		logger.Error("coordinator name failed", "command", "hive", "cwd", dir, "error", err.Error())
		return err
	}
	return Run(Options{
		Home:   home,
		Dir:    dir,
		Name:   name,
		Pane:   pane,
		Update: NewUpdate(out, logger.With("command", "hive", "agent_id", name)),
		Pick:   NewPick(in, out, logger.With("command", "hive", "agent_id", name)),
		Exec:   ExecHarness,
		Guide:  guideText,
		Now:    time.Now,
		Logger: logger,
	})
}

// Run updates the harness CLIs, shows the picker, saves the choice and the
// coordinator record, labels the tab of the pane with the coordinator name,
// and then runs the harness in place of this process. When a live agent in
// another pane has the name by then, for example another bare hive that
// resolved the same name, the record gets the next free name of the
// directory. A quit returns nil and writes nothing.
func Run(opts Options) error {
	logger := opts.Logger.With("command", "hive", "agent_id", opts.Name)
	opts.Update()
	last, hasLast, err := LoadChoice(opts.Home)
	if err != nil {
		logger.Warn("last choice unreadable", "error", err.Error())
		hasLast = false
	}
	choice, ok, err := opts.Pick(last, hasLast)
	if err != nil {
		logger.Error("picker failed", "error", err.Error())
		return fmt.Errorf("picker: %w", err)
	}
	if !ok {
		logger.Info("picker quit")
		return nil
	}
	logger.Info("picker choice", "harness", choice.Harness, "model", choice.Model)
	profile, err := harness.Lookup(choice.Harness)
	if err != nil {
		return err
	}
	scratch, _, err := worktree.Scratch(context.Background(), opts.Home, opts.Dir, logger)
	if err != nil {
		logger.Error("scratch place failed", "cwd", opts.Dir, "error", err.Error())
		return fmt.Errorf("scratch place: %w", err)
	}
	name := opts.Name
	// Another bare hive can take the name after ResolveName, also while the
	// picker is open. Under the layout lock, a taken name gives the next free
	// name of the directory.
	err = agent.Hold(opts.Home, func() error {
		// Read the choice again under the lock: another bare hive can have
		// saved a model since the picker opened.
		current, _, err := LoadChoice(opts.Home)
		if err != nil {
			logger.Warn("last choice unreadable", "error", err.Error())
		}
		if err := SaveChoice(opts.Home, current.remember(choice)); err != nil {
			return err
		}
		if checkName(opts.Home, name, opts.Pane, logger) != nil {
			free, err := ResolveName(opts.Home, opts.Dir, opts.Pane, logger)
			if err != nil {
				return err
			}
			logger.Info("coordinator name changed", "from", name, "to", free)
			name = free
			logger = opts.Logger.With("command", "hive", "agent_id", name)
		}
		record := agent.Record{
			Name:      name,
			Pane:      opts.Pane,
			Harness:   choice.Harness,
			Model:     choice.Model,
			Cwd:       opts.Dir,
			StartedAt: opts.Now(),
		}
		if err := agent.Save(opts.Home, record); err != nil {
			return err
		}
		logger.Info("coordinator record saved", "pane", record.Pane, "harness", record.Harness, "model", record.Model)
		removeOldCoordinators(opts.Home, name, opts.Pane, logger)
		return nil
	})
	if err != nil {
		logger.Error("coordinator record save failed", "error", err.Error())
		return err
	}
	if opts.Pane != "" {
		labelTab(opts.Pane, name, logger)
	}
	binary := profile.Kind()
	inbox, err := profile.InboxArgs(opts.Home)
	if err != nil {
		logger.Error("inbox failed", "harness", choice.Harness, "error", err.Error())
		return fmt.Errorf("message path of %s: %w", choice.Harness, err)
	}
	guideArgs := profile.GuideArgs(opts.Guide)
	args := profile.Args(choice.Model, append(inbox, guideArgs...))
	logger.Info("exec harness", "binary", binary, "args", guide.Redact(args, guideArgs), "cwd", opts.Dir)
	err = opts.Exec(opts.Dir, binary, args, harnessEnv(os.Environ(), opts.Home, scratch))
	var exit *ExitError
	if errors.As(err, &exit) {
		logger.Info("harness exited", "binary", binary, "status", exit.Status)
		return err
	}
	if err != nil {
		logger.Error("exec harness failed", "binary", binary, "error", err.Error())
		return fmt.Errorf("start %s: %w", binary, err)
	}
	return nil
}

// labelTab renames the tab of pane to name. A failure only logs a warning,
// because the harness can run without the label.
func labelTab(pane, name string, logger *slog.Logger) {
	ctx := context.Background()
	info, err := herdr.PaneGet(ctx, pane, herdr.WithLogger(logger))
	if err != nil {
		logger.Warn("coordinator tab label failed", "pane", pane, "error", err.Error())
		return
	}
	if err := herdr.TabRename(ctx, info.TabID, name, herdr.WithLogger(logger)); err != nil {
		logger.Warn("coordinator tab label failed", "pane", pane, "tab", info.TabID, "error", err.Error())
		return
	}
	logger.Info("coordinator tab labeled", "pane", pane, "tab", info.TabID)
}

// harnessEnv returns environ with HIVE_HOME set to home, so the hive commands
// of the harness use the same home when it runs outside the home, and
// HIVE_TMP set to the scratch place.
func harnessEnv(environ []string, home, scratch string) []string {
	env := make([]string, 0, len(environ)+2)
	for _, pair := range environ {
		if !strings.HasPrefix(pair, "HIVE_HOME=") && !strings.HasPrefix(pair, "HIVE_TMP=") {
			env = append(env, pair)
		}
	}
	return append(env, "HIVE_HOME="+home, "HIVE_TMP="+scratch)
}

// ExecHarness changes to dir and runs binary with env in place of this
// process. On Windows it returns when the harness ends, and elsewhere only on
// an error.
func ExecHarness(dir, binary string, args, env []string) error {
	path, err := exec.LookPath(binary)
	if err != nil {
		return err
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	return execute(path, binary, args, env)
}
