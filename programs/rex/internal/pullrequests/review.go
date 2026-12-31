package pullrequests

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

// The types in this file are also the JSON contract with the Lua block in
// ../../blocks/review_files.lua.

// Review holds every changed file of one pull request, at one head commit.
type Review struct {
	Title    string       `json:"title"`
	URL      string       `json:"url"`
	Head     string       `json:"head"`
	Files    []ReviewFile `json:"files"`
	Notice   string       `json:"notice"`
	Progress Progress     `json:"progress"`
}

type ReviewFile struct {
	Path      string    `json:"path"`
	Previous  string    `json:"previous,omitempty"`
	Status    string    `json:"status"`
	Additions int       `json:"additions"`
	Deletions int       `json:"deletions"`
	SHA       string    `json:"sha"`
	Generated bool      `json:"generated"`
	Lines     []Line    `json:"lines"` // Empty when GitHub sends no diff.
	Comments  []Comment `json:"comments"`
}

// Comment is an existing comment on a line, or one that is not sent yet.
type Comment struct {
	Path   string `json:"path"`
	Line   int    `json:"line"` // Zero when the line is no longer in the diff.
	Side   string `json:"side"` // LEFT for removed lines, otherwise RIGHT.
	Author string `json:"author,omitempty"`
	Body   string `json:"body"`
	Code   string `json:"code,omitempty"` // The line's text, to find it again after a push.
}

// Submission is a finished review.
type Submission struct {
	Event    string    `json:"event"`
	Head     string    `json:"head"`
	Body     string    `json:"body"`
	Comments []Comment `json:"comments"`
}

type pullFile struct {
	Filename  string
	Previous  string `json:"previous_filename"`
	Status    string
	Additions int
	Deletions int
	SHA       string
	Patch     string
}

type inlineComment struct {
	User struct{ Login string }
	Path string
	Line int
	Side string
	Body string
}

// Files loads the whole diff with its inline comments and the saved progress.
func (GitHub) Files(ctx context.Context, rawURL string) (Review, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	pull, _, err := endpoints(rawURL)
	if err != nil {
		return Review{}, err
	}
	var summary struct {
		Title string
		Head  struct{ SHA string }
	}
	if err := githubRequest(github).readJSON(ctx, &summary, "api", "--hostname", "github.com", pull); err != nil {
		return Review{}, fmt.Errorf("load pull request: %w", err)
	}
	files, err := readPages[pullFile](ctx, pull+"/files")
	if err != nil {
		return Review{}, fmt.Errorf("load changed files: %w", err)
	}
	review := Review{Title: summary.Title, URL: rawURL, Head: summary.Head.SHA, Files: []ReviewFile{}}
	if len(files) >= changedFilesLimit {
		review.Notice = fmt.Sprintf("GitHub lists at most %d files.", changedFilesLimit)
	}
	comments, err := readPages[inlineComment](ctx, pull+"/comments")
	if err != nil {
		review.Notice = "Could not load comments: " + err.Error()
	}
	byPath := make(map[string][]Comment)
	for _, comment := range comments {
		if comment.Line > 0 { // GitHub clears the line of outdated comments.
			byPath[comment.Path] = append(byPath[comment.Path], Comment{
				Path: comment.Path, Line: comment.Line, Side: comment.Side,
				Author: comment.User.Login, Body: sdk.PlainMarkdown(comment.Body),
			})
		}
	}
	var generated []ReviewFile
	for _, file := range files {
		entry := ReviewFile{
			Path: file.Filename, Previous: file.Previous, Status: file.Status,
			Additions: file.Additions, Deletions: file.Deletions, SHA: file.SHA,
			Generated: isGenerated(file.Filename),
			Lines:     parsePatch(file.Filename, file.Patch),
			Comments:  append([]Comment{}, byPath[file.Filename]...),
		}
		if entry.Generated {
			generated = append(generated, entry)
		} else {
			review.Files = append(review.Files, entry)
		}
	}
	// The block shows files below their folder, so keep each folder together.
	slices.SortStableFunc(review.Files, func(first, second ReviewFile) int {
		return cmp.Or(strings.Compare(path.Dir(first.Path), path.Dir(second.Path)), strings.Compare(first.Path, second.Path))
	})
	// Generated files are rarely worth reading, so they go last.
	review.Files = append(review.Files, generated...)
	saved, err := loadProgress(rawURL)
	if err != nil {
		review.Notice = "Could not load your saved progress: " + err.Error()
	}
	review.Progress = saved.moveTo(review.Files)
	return review, nil
}

var generatedNames = map[string]bool{
	"bun.lock": true, "bun.lockb": true, "Cargo.lock": true, "composer.lock": true,
	"flake.lock": true, "Gemfile.lock": true, "go.sum": true, "gradle.lockfile": true,
	"lazy-lock.json": true, "package-lock.json": true, "Package.resolved": true, "pnpm-lock.yaml": true,
	"Podfile.lock": true, "poetry.lock": true, "uv.lock": true, "yarn.lock": true,
}

func isGenerated(name string) bool {
	if generatedNames[path.Base(name)] {
		return true
	}
	for _, suffix := range []string{".min.js", ".min.css", ".map", ".snap", ".pb.go", "_pb2.py"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// WholeFile returns every line of a file at the given commit.
func (GitHub) WholeFile(ctx context.Context, rawURL, head, name string) ([]Line, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	pull, _, err := endpoints(rawURL)
	if err != nil {
		return nil, err
	}
	if !isCommit(head) || name == "" {
		return nil, errors.New("a file needs a path and a commit")
	}
	parts := strings.Split(name, "/")
	for index, part := range parts {
		parts[index] = url.PathEscape(part)
	}
	repository := pull[:strings.LastIndex(pull, "/pulls/")]
	content, err := github(ctx, "api", "--hostname", "github.com", "-H", "Accept: application/vnd.github.raw",
		repository+"/contents/"+strings.Join(parts, "/")+"?ref="+head)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", name, err)
	}
	if bytes.IndexByte(content, 0) >= 0 {
		return nil, errors.New("this is a binary file")
	}
	return wholeFile(name, string(content)), nil
}

func isCommit(text string) bool {
	return len(text) >= 40 && strings.Trim(text, "0123456789abcdef") == ""
}

// Submit posts the review, then clears the comments that it contained.
func (GitHub) Submit(ctx context.Context, rawURL string, submission Submission) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	pull, _, err := endpoints(rawURL)
	if err != nil {
		return err
	}
	switch submission.Event {
	case "APPROVE", "COMMENT", "REQUEST_CHANGES":
	default:
		return fmt.Errorf("unknown review event %q", submission.Event)
	}
	if !isCommit(submission.Head) {
		return errors.New("a review needs the commit that it is about")
	}
	type lineComment struct {
		Path string `json:"path"`
		Line int    `json:"line"`
		Side string `json:"side"`
		Body string `json:"body"`
	}
	payload := struct {
		Commit   string        `json:"commit_id"`
		Event    string        `json:"event"`
		Body     string        `json:"body,omitempty"`
		Comments []lineComment `json:"comments"`
	}{Commit: submission.Head, Event: submission.Event, Comments: []lineComment{}}
	body := []string{}
	if text := strings.TrimSpace(submission.Body); text != "" {
		body = append(body, text)
	}
	for _, comment := range submission.Comments {
		if comment.Line > 0 {
			payload.Comments = append(payload.Comments, lineComment{comment.Path, comment.Line, comment.Side, comment.Body})
		} else {
			// Its line left the diff, so it goes in the main text.
			body = append(body, fmt.Sprintf("`%s`: %s", comment.Path, comment.Body))
		}
	}
	payload.Body = strings.Join(body, "\n\n")
	if payload.Body == "" && (payload.Event == "REQUEST_CHANGES" || payload.Event == "COMMENT" && len(payload.Comments) == 0) {
		return errors.New("write a message or a comment first")
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := postJSON(ctx, pull+"/reviews", encoded); err != nil {
		return err
	}
	saved, err := loadProgress(rawURL)
	if err == nil {
		saved.Comments = nil
		err = SaveProgress(rawURL, saved)
	}
	if err != nil {
		return fmt.Errorf("the review was sent, but its saved comments remain: %w", err)
	}
	return nil
}

func postJSON(ctx context.Context, endpoint string, payload []byte) error {
	command := exec.CommandContext(ctx, "gh", "api", "--hostname", "github.com", "--method", "POST", endpoint, "--input", "-")
	command.Env = append(os.Environ(), "GH_HOST=github.com", "GH_PROMPT_DISABLED=1")
	command.Stdin = bytes.NewReader(payload)
	var failure bytes.Buffer
	command.Stderr = &failure
	output, err := command.Output()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("no answer from GitHub, so check whether the review was sent: %w", ctx.Err())
	}
	// gh prints the reasons on standard output and only a summary on standard error.
	var answer struct {
		Message string
		Errors  []any
	}
	if json.Unmarshal(output, &answer) == nil && answer.Message != "" {
		message := answer.Message
		for _, reason := range answer.Errors {
			if details, ok := reason.(map[string]any); ok {
				reason = details["message"]
			}
			if text, ok := reason.(string); ok {
				message += ": " + text
			}
		}
		return errors.New(message)
	}
	if message := strings.TrimSpace(failure.String()); message != "" {
		return errors.New(message)
	}
	return err
}
