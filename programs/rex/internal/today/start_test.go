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
