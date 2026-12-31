// Command rex-today supplies the Today block with data, starts agents and moves
// issues.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/today"
)

func main() {
	var request today.Request
	flag.StringVar(&request.Kind, "json", "list", "what to do and print: saved, list, details, folders, brief, start, states or move")
	flag.StringVar(&request.URL, "url", "", "issue, or pull request for --json=details")
	flag.StringVar(&request.Folder, "folder", "", "repository for --json=brief and --json=start")
	flag.StringVar(&request.Pull, "pull", "", "pull request of the issue, for --json=folders")
	flag.StringVar(&request.State, "state", "", "ID of the new state for --json=move")
	flag.IntVar(&request.Step, "step", 0, "columns to move by for --json=move, instead of --state")
	claude := flag.String("claude", "", "Claude Code program, for its background sessions")
	workspace := flag.String("workspace", "", "folder that holds the repositories")
	flag.Parse()
	if err := today.New(*claude, *workspace).WriteJSON(context.Background(), os.Stdout, request); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
