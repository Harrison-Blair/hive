// Package read wires the agent read command.
package read

import (
	"log/slog"

	"github.com/Harrison-Blair/hive/cmd/common"
	agentread "github.com/Harrison-Blair/hive/internal/agent/read"
	"github.com/Harrison-Blair/hive/internal/lib/output"
	"github.com/spf13/cobra"
)

// maxLines is the row limit of herdr pane.read.
const maxLines = 1000

// New creates the agent read command.
func New() *cobra.Command {
	command := &cobra.Command{
		Use:   "read NAME",
		Short: "print the last terminal lines of an agent",
		Args:  cobra.ExactArgs(1),
	}
	command.Flags().Int("lines", 80, "at most 1000")
	command.RunE = func(cmd *cobra.Command, args []string) error {
		return common.Run(cmd, "agent read", args[0], func(home string, logger *slog.Logger) (output.Envelope, string, error) {
			lines, _ := cmd.Flags().GetInt("lines")
			if lines < 1 || lines > maxLines {
				return output.Envelope{}, "", &common.UsageError{Message: "--lines must be from 1 to 1000"}
			}
			envelope := agentread.Run(cmd.Context(), home, agentread.Options{Name: args[0], Lines: lines, Logger: logger})
			return envelope, agentread.Text(envelope), nil
		})
	}
	return command
}
