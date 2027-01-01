//go:build integration

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStatus(t *testing.T) {
	_, remote, upstream, repo := fixture(t)
	check := func(want string, tone tone, status outcome) {
		t.Helper()
		got := showStatus(t.Context(), repo)
		if got.detail != want || got.tone != tone || got.status != status {
			t.Errorf("status = %+v, want %q", got, want)
		}
	}
	check("Up to date", plain, ok)

	head := gitTest(t, repo.path, "rev-parse", "HEAD")
	gitTest(t, upstream, "commit", "--allow-empty", "-m", "Upstream")
	gitTest(t, upstream, "push")
	check("1 to pull · stable", info, ok)
	write(t, filepath.Join(repo.path, "draft"), "x")
	write(t, filepath.Join(repo.path, "shared"), "y")
	check("2 uncommitted files · 1 to pull · stable", warning, ok)
	gitTest(t, repo.path, "commit", "-am", "Local")
	check("Diverged · 1 to push, 1 to pull · 1 uncommitted file · stable", bad, ok)
	if err := os.Remove(filepath.Join(repo.path, "draft")); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo.path, "reset", "--hard", "origin/stable")
	gitTest(t, repo.path, "commit", "--allow-empty", "-m", "Local")
	check("1 to push · stable", warning, ok)

	gitTest(t, repo.path, "switch", "-c", "topic")
	check("Not pushed yet · topic", warning, ok)
	gitTest(t, repo.path, "push", "origin", "topic")
	check("No upstream set · topic", warning, ok)
	gitTest(t, repo.path, "push", "-u", "origin", "topic")
	gitTest(t, upstream, "push", "origin", "--delete", "topic")
	check("Deleted on the remote · topic", warning, ok)
	gitTest(t, repo.path, "switch", "--detach", head)
	check("Not on a branch · "+gitTest(t, repo.path, "rev-parse", "--short", "HEAD"), warning, ok)

	gitTest(t, repo.path, "switch", "stable")
	if err := os.Rename(remote, remote+"-gone"); err != nil {
		t.Fatal(err)
	}
	if got := showStatus(t.Context(), repo); got.status != failed || got.tone != bad {
		t.Errorf("status without the remote = %+v", got)
	}
}
