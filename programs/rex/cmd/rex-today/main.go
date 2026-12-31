// Command rex-today prints the data of the Today block.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/today"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

func main() {
	kind := flag.String("json", "list", "what to print: saved, list or details")
	url := flag.String("url", "", "issue or pull request for --json=details")
	claude := flag.String("claude", "", "Claude Code program, for its background sessions")
	flag.Parse()
	if err := sdk.WriteJSON(context.Background(), os.Stdout, today.New(*claude), *kind, *url); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
