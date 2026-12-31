package today

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/linear"
)

func TestFolders(t *testing.T) {
	root := t.TempDir()
	for _, folder := range []string{"alpha/.git", "team/shop/.git", "zeta/.git", "notes/a/b/.git", ".hidden/.git", "alpha/nested/.git"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "worktree"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "worktree", ".git"), []byte("gitdir: x"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := Source{Workspace: root, folders: filepath.Join(t.TempDir(), "cache", "folders.json")}
	const link = "https://linear.app/acme/issue/ENG-1/x"
	check := func(pull string, want ...string) {
		t.Helper()
		folders, err := source.Folders(link, pull)
		var names []string
		for _, folder := range folders {
			names = append(names, folder.Name)
		}
		if err != nil || !slices.Equal(names, want) {
			t.Errorf("Folders(%q) = %v, %v, want %v", pull, names, err, want)
		}
	}
	check("", "alpha", "team/shop", "zeta")
	source.remember(link, filepath.Join(root, "zeta"))
	check("", "zeta", "alpha", "team/shop")
	check("https://github.com/acme/shop/pull/1", "team/shop", "zeta", "alpha")
}

func TestDescribeWork(t *testing.T) {
	work := describeWork(linear.Details{
		Identifier: "ENG-1", Title: "Fix\nretry", URL: "https://linear.app/acme/issue/ENG-1/x", BranchName: "ben/eng-1",
		Description: "It fails.",
	})
	if work.Name != "ENG-1 Fix retry" {
		t.Errorf("name = %q", work.Name)
	}
	for _, want := range []string{"It fails.", "ben/eng-1", "<ticket>", "</ticket>"} {
		if !strings.Contains(work.Brief, want) {
			t.Errorf("brief misses %q:\n%s", want, work.Brief)
		}
	}
}

func TestStartThread(t *testing.T) {
	folder := t.TempDir()
	claude := filepath.Join(t.TempDir(), "claude")
	write := func(script string) {
		if err := os.WriteFile(claude, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	work := Work{Name: "ENG-1 Fix", Brief: "Do it"}

	write(`printf '%s|' "$PWD" "$@" > called; echo 'Starting background service…'; echo 'backgrounded · 7c5dcf5d · ENG-1 Fix'`)
	id, err := startThread(t.Context(), claude, folder, work)
	if err != nil || id != "7c5dcf5d" {
		t.Fatalf("startThread() = %q, %v", id, err)
	}
	called, _ := os.ReadFile(filepath.Join(folder, "called"))
	if want := "|--bg|--name|ENG-1 Fix|Do it|"; !strings.HasSuffix(string(called), want) {
		t.Errorf("claude got %q, want %q", called, want)
	}

	write("echo 'Workspace not trusted' >&2; exit 1")
	if _, err := startThread(t.Context(), claude, folder, work); err == nil || err.Error() != "Workspace not trusted" {
		t.Errorf("error = %v", err)
	}
	write("echo hello")
	if _, err := startThread(t.Context(), claude, folder, work); err == nil {
		t.Error("output without a session should fail")
	}
}
