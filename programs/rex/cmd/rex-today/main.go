// Command rex-today supplies the Today block with data, and starts agents.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/today"
)

func main() {
	kind := flag.String("json", "list", "what to print: saved, list, details, folders, brief or start")
	url := flag.String("url", "", "issue, or pull request for --json=details")
	folder := flag.String("folder", "", "repository for --json=brief and --json=start")
	pull := flag.String("pull", "", "pull request of the issue, for --json=folders")
	claude := flag.String("claude", "", "Claude Code program, for its background sessions")
	workspace := flag.String("workspace", "", "folder that holds the repositories")
	flag.Parse()
	source := today.New(*claude, *workspace)
	if err := source.WriteJSON(context.Background(), os.Stdout, *kind, *url, *folder, *pull); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
