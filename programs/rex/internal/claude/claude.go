// Package claude lists and starts the background sessions of Claude Code.
package claude

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Thread is a background session. Sessions returns the other kind too.
type Thread struct {
	ID, SessionID, Name, Kind, State, CWD, WaitingFor string
	StartedAt                                         int64
}

// Threads returns the background sessions, newest first. program is the Claude
// Code program.
func Threads(ctx context.Context, program string) ([]Thread, error) {
	output, err := listSessions(ctx, program)
	if err != nil {
		return nil, err
	}
	return ParseThreads(output)
}

// FindSession returns the session with this full ID, of any kind, or nil if
// Claude Code does not list it.
func FindSession(ctx context.Context, program, id string) (*Thread, error) {
	output, err := listSessions(ctx, program)
	if err != nil {
		return nil, err
	}
	var sessions []Thread
	if err := json.Unmarshal(output, &sessions); err != nil {
		return nil, fmt.Errorf("decode the list of Claude sessions: %w", err)
	}
	for index := range sessions {
		if sessions[index].SessionID == id {
			return &sessions[index], nil
		}
	}
	return nil, nil
}

func listSessions(ctx context.Context, program string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, program, "agents", "--json", "--all").Output()
	if err != nil {
		return nil, commandError(err)
	}
	return output, nil
}

// ParseThreads reads the output of "claude agents --json".
func ParseThreads(output []byte) ([]Thread, error) {
	var threads []Thread
	if err := json.Unmarshal(output, &threads); err != nil {
		return nil, fmt.Errorf("decode the list of Claude threads: %w", err)
	}
	threads = slices.DeleteFunc(threads, func(thread Thread) bool {
		return thread.Kind != "background" || thread.ID == ""
	})
	slices.SortStableFunc(threads, func(a, b Thread) int { return cmp.Compare(b.StartedAt, a.StartedAt) })
	return threads, nil
}

// Mentions says if a text names the identifier of a ticket or an idea: ENG-1 is
// in "Fix ENG-1", but not in "Fix ENG-12". The work on a ticket or an idea is
// found by the identifier in the thread's name.
func Mentions(text, identifier string) bool {
	return regexp.MustCompile(`(?i)(^|[^a-z0-9])` + regexp.QuoteMeta(identifier) + `($|[^a-z0-9])`).MatchString(text)
}

// Project is the folder that the thread was started in. A thread works in a
// worktree of it, if worktree is not empty.
func (thread Thread) Project() (folder, worktree string) {
	folder, name, found := strings.Cut(thread.CWD, "/.claude/worktrees/")
	if found {
		name, _, _ = strings.Cut(name, "/")
		worktree = folder + "/.claude/worktrees/" + name
	}
	return folder, worktree
}

var startedLine = regexp.MustCompile(`(?m)^backgrounded · (\S+)`)

// Start runs a background session in the folder and returns its ID.
func Start(ctx context.Context, program, folder, name, brief string) (string, error) {
	// Claude Code waits up to two minutes for its background service.
	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, program, "--bg", "--name", name, brief)
	command.Dir = folder
	output, err := command.Output()
	if err != nil {
		return "", commandError(err)
	}
	started := startedLine.FindSubmatch(output)
	if started == nil {
		return "", errors.New("Claude Code did not say which session it started")
	}
	return string(started[1]), nil
}

// commandError returns the first line that a failed command printed.
func commandError(err error) error {
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		if line, _, _ := strings.Cut(strings.TrimSpace(string(failed.Stderr)), "\n"); line != "" {
			return errors.New(line)
		}
	}
	return err
}
