package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/macoslinks"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

func main() {
	view, title, err := parseOptions(os.Args[1:])
	if err == nil {
		err = sdk.Run(context.Background(), title, pullrequests.NewGitHub(view), macoslinks.Actions{})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func parseOptions(arguments []string) (pullrequests.View, string, error) {
	flags := flag.NewFlagSet("rex-prs", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	viewName := flags.String("view", "mine", "pull request view: mine or review-requested")
	if err := flags.Parse(arguments); err != nil {
		return 0, "", err
	}
	if flags.NArg() > 0 {
		return 0, "", fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	switch *viewName {
	case "mine":
		return pullrequests.ViewMyPullRequests, "My open pull requests", nil
	case "review-requested":
		return pullrequests.ViewReviewRequests, "Pull requests to review", nil
	default:
		return 0, "", fmt.Errorf("unknown pull request view %q; want mine or review-requested", *viewName)
	}
}
