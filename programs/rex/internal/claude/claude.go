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

// Thread is a background session.
type Thread struct {
	ID, Name, Kind, State, CWD, WaitingFor string
	StartedAt                              int64
}

// Threads returns the background sessions, newest first. program is the Claude
// Code program.
func Threads(ctx context.Context, program string) ([]Thread, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, program, "agents", "--json", "--all").Output()
	if err != nil {
		return nil, commandError(err)
	}
	return ParseThreads(output)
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
