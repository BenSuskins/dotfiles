package main

import (
	"fmt"
	"log/slog"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/BenSuskins/dotfiles/programs/repos/internal/macoslinks"
	"github.com/BenSuskins/dotfiles/programs/repos/internal/pullrequests"
	"github.com/BenSuskins/dotfiles/programs/repos/rexplugin"
	"github.com/spf13/cobra"
)

func pullRequestsCommand() *cobra.Command {
	var timingsPath string
	command := &cobra.Command{
		Use:   "prs",
		Short: "Browse your open GitHub pull requests",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			var timings *slog.Logger
			if timingsPath != "" {
				file, err := os.OpenFile(timingsPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
				if err != nil {
					return fmt.Errorf("open timing log: %w", err)
				}
				defer file.Close()
				timings = slog.New(slog.NewTextHandler(file, nil))
			}
			ctx := command.Context()
			_, err := tea.NewProgram(
				rexplugin.New(ctx, "My open pull requests", pullrequests.NewGitHub(timings), macoslinks.Actions{}),
				tea.WithContext(ctx),
				tea.WithOutput(command.OutOrStdout()),
			).Run()
			return err
		},
	}
	command.Flags().StringVar(&timingsPath, "timings-file", "", "Append PR list timing measurements to this file")
	return command
}
