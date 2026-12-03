// Package send wires the agent send command.
package send

import (
	"log/slog"
	"os"
	"strings"

	"github.com/Harrison-Blair/hive/cmd/common"
	agentsend "github.com/Harrison-Blair/hive/internal/agent/send"
	"github.com/Harrison-Blair/hive/internal/lib/output"
	"github.com/spf13/cobra"
)

// New creates the agent send command.
func New() *cobra.Command {
	command := &cobra.Command{
		Use:   "send NAME[,NAME...] TEXT",
		Short: "send a prompt to an agent",
		Args:  cobra.ExactArgs(2),
	}
	command.Flags().Bool("wait", false, "wait until the agent is idle or done again")
	command.RunE = func(cmd *cobra.Command, args []string) error {
		names := strings.Split(args[0], ",")
		if len(names) > 1 {
			return runList(cmd, names, args[1])
		}
		return common.Run(cmd, "agent send", args[0], func(home string, logger *slog.Logger) (output.Envelope, string, error) {
			wait, _ := cmd.Flags().GetBool("wait")
			envelope := agentsend.Run(cmd.Context(), home, agentsend.Options{
				Name:       args[0],
				Text:       args[1],
				Wait:       wait,
				CallerPane: os.Getenv("HERDR_PANE_ID"),
				Logger:     logger,
			})
			return envelope, agentsend.Text(envelope), nil
		})
	}
	return command
}

// runList checks the list of names and sends TEXT to each name. The command
// events have no target; each delivery logs its own target.
func runList(cmd *cobra.Command, names []string, text string) error {
	return common.Run(cmd, "agent send", "", func(home string, logger *slog.Logger) (output.Envelope, string, error) {
		seen := map[string]bool{}
		for _, name := range names {
			if name == "" {
				return output.Envelope{}, "", &common.UsageError{Message: "NAME list has an empty name"}
			}
			if seen[name] {
				return output.Envelope{}, "", &common.UsageError{Message: "NAME list repeats " + name}
			}
			seen[name] = true
		}
		if wait, _ := cmd.Flags().GetBool("wait"); wait {
			return output.Envelope{}, "", &common.UsageError{Message: "--wait takes one NAME"}
		}
		envelope := agentsend.RunList(cmd.Context(), home, names, agentsend.Options{
			Text:       text,
			CallerPane: os.Getenv("HERDR_PANE_ID"),
			Logger:     logger,
		})
		return envelope, agentsend.Text(envelope), nil
	})
}
