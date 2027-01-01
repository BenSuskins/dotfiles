package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
)

type reviewSource interface {
	Files(ctx context.Context, url string) (pullrequests.Review, error)
	WholeFile(ctx context.Context, url, head, path string) ([]pullrequests.Line, error)
	Checkout(ctx context.Context, url, head string) (string, error)
	Submit(ctx context.Context, url string, submission pullrequests.Submission) error
}

var reviewKinds = map[string]bool{"files": true, "file": true, "checkout": true, "progress": true, "submit": true}

// writeReview handles the JSON requests of the file review. Progress and submit
// read their content from input.
func writeReview(ctx context.Context, input io.Reader, output io.Writer, source reviewSource, request jsonRequest) error {
	if request.url == "" {
		return fmt.Errorf("--json=%s needs --url", request.kind)
	}
	var result any = struct{}{}
	var err error
	switch request.kind {
	case "files":
		result, err = source.Files(ctx, request.url)
	case "file":
		result, err = source.WholeFile(ctx, request.url, request.head, request.path)
	case "checkout":
		var directory string
		directory, err = source.Checkout(ctx, request.url, request.head)
		result = map[string]string{"directory": directory}
	case "progress":
		var progress pullrequests.Progress
		if err = decode(input, &progress); err == nil {
			err = pullrequests.SaveProgress(request.url, progress)
		}
	case "submit":
		var submission pullrequests.Submission
		if err = decode(input, &submission); err == nil {
			err = source.Submit(ctx, request.url, submission)
		}
	default:
		err = errors.New("unknown review request")
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(result)
}

func decode(input io.Reader, destination any) error {
	if err := json.NewDecoder(input).Decode(destination); err != nil {
		return fmt.Errorf("read the JSON input: %w", err)
	}
	return nil
}

var handoffKinds = map[string]bool{"folders": true, "brief": true, "start": true}

// writeHandoff gives a pull request to Claude Code.
func writeHandoff(ctx context.Context, output io.Writer, request jsonRequest) error {
	result, err := pullrequests.GitHub{}.Handoff(ctx, pullrequests.HandoffRequest{
		Kind: request.kind, URL: request.url, Folder: request.folder, Workspace: request.workspace, Claude: request.claude,
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(result)
}
