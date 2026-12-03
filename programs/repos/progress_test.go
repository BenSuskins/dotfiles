package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRunWorkersUsesAvailableSlots(t *testing.T) {
	for _, test := range []struct {
		name string
		jobs int
	}{
		{"default capacity", 8},
		{"lower override", 2},
		{"higher override", 10},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			targets := make([]repository, 12)
			release := make(chan struct{})
			events := runWorkers(ctx, targets, test.jobs, func(ctx context.Context, _ repository) result {
				select {
				case <-release:
					return result{status: ok}
				case <-ctx.Done():
					return result{status: failed}
				}
			})
			for range test.jobs {
				select {
				case message := <-events:
					if message.started.IsZero() {
						t.Fatal("expected a start event")
					}
				case <-ctx.Done():
					t.Fatal("worker slots were not filled")
				}
			}
			select {
			case <-events:
				t.Fatal("started work past the configured limit")
			default:
			}
			release <- struct{}{}
			for range 2 {
				select {
				case <-events:
				case <-ctx.Done():
					t.Fatal("remaining work did not start when a slot opened")
				}
			}
			close(release)
			for range events {
			}
		})
	}
}

func TestPlainSummary(t *testing.T) {
	targets := []repository{{name: "healthy"}, {name: "needs review"}, {name: "failed"}}
	var output bytes.Buffer
	err := run(t.Context(), &output, targets, 8, func(_ context.Context, repo repository) result {
		switch repo.name {
		case "healthy":
			return result{status: ok, branch: "main", detail: "Updated · 2 new commits"}
		case "needs review":
			return result{status: skipped, branch: "topic", detail: "Uncommitted changes"}
		default:
			return result{status: failed, detail: "Fetch failed"}
		}
	})
	if !errors.Is(err, errFailed) {
		t.Fatalf("error = %v, want %v", err, errFailed)
	}
	summary := output.String()
	for _, want := range []string{"Updated · 2 new commits", "1 succeeded · 1 skipped · 1 failed", "Uncommitted changes", "Fetch failed"} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary does not contain %q: %s", want, summary)
		}
	}
	if strings.Contains(summary, "\x1b") {
		t.Fatalf("plain output contains terminal escapes: %q", summary)
	}
}
