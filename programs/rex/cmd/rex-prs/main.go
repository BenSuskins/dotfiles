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
	view, title, request, err := parseOptions(os.Args[1:])
	if err == nil && handoffKinds[request.kind] {
		err = writeHandoff(context.Background(), os.Stdout, request)
	} else if err == nil && reviewKinds[request.kind] {
		err = writeReview(context.Background(), os.Stdin, os.Stdout, pullrequests.NewGitHub(view), request)
	} else if err == nil && request.kind != "" {
		err = sdk.WriteJSON(context.Background(), os.Stdout, pullrequests.NewGitHub(view), request.kind, request.url)
	} else if err == nil {
		err = sdk.Run(context.Background(), title, pullrequests.NewGitHub(view), macoslinks.Actions{})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// jsonRequest selects machine-readable output instead of the dashboard.
type jsonRequest struct {
	kind string // Empty, saved, list, details, or one of reviewKinds or handoffKinds.
	url  string // The pull request, for all but saved and list.
	head string // The commit, for file and checkout.
	path string // The file, for file.

	// For handoffKinds.
	folder, workspace, claude string
}

func parseOptions(arguments []string) (pullrequests.View, string, jsonRequest, error) {
	var request jsonRequest
	flags := flag.NewFlagSet("rex-prs", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	viewName := flags.String("view", "mine", "pull request view: mine or review-requested")
	flags.StringVar(&request.kind, "json", "", "print JSON: saved, list, details, files, file, checkout, progress, submit, folders, brief or start")
	flags.StringVar(&request.url, "url", "", "pull request URL")
	flags.StringVar(&request.head, "head", "", "commit for --json=file and --json=checkout")
	flags.StringVar(&request.path, "path", "", "file for --json=file")
	flags.StringVar(&request.folder, "folder", "", "repository for --json=brief and --json=start")
	flags.StringVar(&request.workspace, "workspace", "", "folder that holds the repositories, for --json=folders")
	flags.StringVar(&request.claude, "claude", "", "Claude Code program, for --json=start")
	if err := flags.Parse(arguments); err != nil {
		return 0, "", request, err
	}
	if flags.NArg() > 0 {
		return 0, "", request, fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	switch *viewName {
	case "mine":
		return pullrequests.ViewMyPullRequests, "My open pull requests", request, nil
	case "review-requested":
		return pullrequests.ViewReviewRequests, "Pull requests to review", request, nil
	default:
		return 0, "", request, fmt.Errorf("unknown pull request view %q; want mine or review-requested", *viewName)
	}
}
