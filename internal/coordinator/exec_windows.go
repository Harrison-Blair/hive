package coordinator

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// execute runs the program at path in the console of this process and waits
// for its end, because Windows cannot replace a process. A status other than
// zero gives an ExitError.
func execute(path, _ string, args, env []string) error {
	// Windows sends Ctrl+C to each process of the console. The harness
	// decides what it does, so hive must only survive it. The channel is
	// never read: signal.Ignore would leave the default, the end of hive.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	cmd := exec.Command(path, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return &ExitError{Status: exit.ExitCode()}
	}
	return err
}
