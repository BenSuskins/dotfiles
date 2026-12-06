package main

import (
	"context"
	"fmt"
	"os"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/macoslinks"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

func main() {
	if err := sdk.Run(context.Background(), "My open pull requests", pullrequests.NewGitHub(), macoslinks.Actions{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
