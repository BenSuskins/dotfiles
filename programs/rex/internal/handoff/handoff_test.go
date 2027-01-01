package handoff

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFolderOf(t *testing.T) {
	workspace := t.TempDir()
	for folder, remote := range map[string]string{
		"renamed":   "git@github.com:Acme/Shop.git",
		"shop":      "https://github.com/other/shop",
		"shop-tool": "https://github.com/acme/shop-tool.git",
		"local":     "",
	} {
		path := filepath.Join(workspace, folder)
		commands := [][]string{{"init", "--quiet", path}}
		if remote != "" {
			commands = append(commands, []string{"-C", path, "remote", "add", "origin", remote})
		}
		for _, arguments := range commands {
			if output, err := exec.Command("git", arguments...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %s", arguments, output)
			}
		}
	}
	for repository, want := range map[string]string{"acme/shop": "renamed", "other/shop": "shop", "acme/shop-tool": "shop-tool", "acme/tool": ""} {
		folder, err := FolderOf(t.Context(), workspace, repository)
		if folder.Name != want || (err == nil) != (want != "") || folder.Only != (want != "") {
			t.Errorf("FolderOf(%q) = %+v, %v, want %q", repository, folder, err, want)
		}
	}
}

func TestStartFindsTheSessionOfTheSameWork(t *testing.T) {
	program := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
if [ "$1" = agents ]; then
echo '[{"id":"old","kind":"background","name":"shop #42 Fix","cwd":"/work/shop/.claude/worktrees/x"}]'; exit; fi
echo "backgrounded · new · $3"`
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	for _, test := range []struct{ folder, identifier, want string }{
		{"/work/shop", "shop #42", "old"},
		{other, "shop #42", "new"}, // Another clone.
		{other, "shop #4", "new"},
		{other, "", "new"},
	} {
		work, err := Start(t.Context(), program, test.folder, test.identifier, Work{Name: "n", Brief: "b"})
		if err != nil || work.ID != test.want {
			t.Errorf("Start(%q, %q) = %+v, %v, want %q", test.folder, test.identifier, work, err, test.want)
		}
	}
	if _, err := Start(t.Context(), "", other, "", Work{}); err == nil {
		t.Error("no program should fail")
	}
}
