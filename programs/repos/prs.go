package main

import (
	tea "charm.land/bubbletea/v2"
	"github.com/BenSuskins/dotfiles/repos/internal/links"
	"github.com/BenSuskins/dotfiles/repos/internal/pullrequests"
	"github.com/spf13/cobra"
)

func pullRequestsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "prs",
		Short: "Browse your open GitHub pull requests",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			ctx := command.Context()
			_, err := tea.NewProgram(
				links.New(ctx, "My open pull requests", pullrequests.GitHub{}),
				tea.WithContext(ctx),
				tea.WithOutput(command.OutOrStdout()),
			).Run()
			return err
		},
	}
}
