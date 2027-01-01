package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

var errFailed = errors.New("one or more repositories failed")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := newCommand().ExecuteContext(ctx); err != nil {
		switch {
		case errors.Is(err, context.Canceled):
			os.Exit(130)
		case errors.Is(err, errFailed):
			os.Exit(1)
		default:
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func newCommand() *cobra.Command {
	var jobs int
	var forcePull, forceMain, deleteItems, force bool
	root := &cobra.Command{
		Use:               "repos",
		Short:             "Run Git operations across local repositories",
		SilenceUsage:      true,
		SilenceErrors:     true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.PersistentFlags().IntVarP(&jobs, "jobs", "j", 8, "Maximum number of repositories to process at once")
	add := func(name, description string, show view, work operation) *cobra.Command {
		command := &cobra.Command{
			Use:   name,
			Short: description,
			Args:  cobra.NoArgs,
			RunE: func(command *cobra.Command, _ []string) error {
				if jobs < 1 {
					return fmt.Errorf("--jobs must be at least 1")
				}
				directory, err := os.Getwd()
				if err != nil {
					return err
				}
				targets, err := discover(command.Context(), directory)
				if err != nil {
					return err
				}
				return run(command.Context(), command.OutOrStdout(), targets, jobs, work, show)
			},
		}
		root.AddCommand(command)
		return command
	}
	add("branch", "Show the current branch in each checkout", viewBranches, showBranch)
	add("status", "Fetch, then show what each checkout has to commit, push or pull", viewStatus, showStatus)
	pullCommand := add("pull", "Fast-forward each current branch from its upstream", viewUpdates, func(ctx context.Context, repo repository) result {
		return pull(ctx, repo, forcePull)
	})
	mainCommand := add("main", "Switch to each remote's default branch and fast-forward", viewUpdates, func(ctx context.Context, repo repository) result {
		outcome := switchToDefault(ctx, repo, forceMain)
		outcome.branch = ""
		return outcome
	})
	const forceDescription = "Discard staged and unstaged changes and remove untracked files before updating (keeps ignored files)"
	pullCommand.Flags().BoolVar(&forcePull, "force", false, forceDescription)
	mainCommand.Flags().BoolVar(&forceMain, "force", false, forceDescription)
	pruneCommand := add("prune", "Preview cleanup of merged worktrees, their branches, and stale remote-tracking refs", viewCleanup, func(ctx context.Context, repo repository) result {
		return prune(ctx, repo, pruneOptions{deleteItems: deleteItems, force: force}, githubMerged)
	})
	pruneCommand.Flags().BoolVar(&deleteItems, "delete", false, "Apply eligible worktree, local branch, and ref removals")
	pruneCommand.Flags().BoolVar(&force, "force", false, "With --delete, also discard local edits in eligible dirty worktrees")
	pruneCommand.PreRunE = func(_ *cobra.Command, _ []string) error {
		if force && !deleteItems {
			return fmt.Errorf("--force requires --delete")
		}
		return nil
	}
	add("prs", "List your open GitHub pull requests for each checkout", viewPullRequests, showPullRequests)
	return root
}
