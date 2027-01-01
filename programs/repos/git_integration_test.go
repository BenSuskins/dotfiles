//go:build integration

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func gitTest(t *testing.T, path string, arguments ...string) string {
	t.Helper()
	output, err := git(t.Context(), path, arguments...)
	if err != nil {
		t.Fatal(err)
	}
	return output
}

func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func write(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
		t.Fatal(err)
	}
}

func identity(t *testing.T, path string) {
	t.Helper()
	gitTest(t, path, "config", "user.email", "repos@example.invalid")
	gitTest(t, path, "config", "user.name", "Repos Test")
	gitTest(t, path, "config", "core.hooksPath", "/dev/null")
	gitTest(t, path, "config", "commit.gpgsign", "false")
}

func fixture(t *testing.T) (workspace, remote, upstream string, repo repository) {
	t.Helper()
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	root := t.TempDir()
	workspace = mkdir(t, filepath.Join(root, "workspace"))
	remote = filepath.Join(root, "origin.git")
	upstream = filepath.Join(root, "upstream")
	gitTest(t, root, "init", "--bare", "-b", "stable", remote)
	gitTest(t, root, "clone", remote, upstream)
	identity(t, upstream)
	write(t, filepath.Join(upstream, "shared"), "original")
	gitTest(t, upstream, "add", ".")
	gitTest(t, upstream, "commit", "-m", "Create stable")
	gitTest(t, upstream, "push", "-u", "origin", "stable")
	repo = repository{path: filepath.Join(workspace, "repo"), name: "repo"}
	gitTest(t, workspace, "clone", remote, repo.path)
	identity(t, repo.path)
	return
}

func TestDiscoverPrimaryAndInvocationCheckout(t *testing.T) {
	workspace, _, _, repo := fixture(t)
	linked := filepath.Join(workspace, "linked worktree")
	gitTest(t, repo.path, "worktree", "add", "-b", "topic", linked, "stable")
	subdirectory := mkdir(t, filepath.Join(linked, "nested"))
	gitTest(t, mkdir(t, filepath.Join(workspace, "outer", "inner")), "init")
	repositories, err := discover(t.Context(), workspace)
	if err != nil || !reflect.DeepEqual(repositories, []repository{repo}) {
		t.Fatalf("workspace discovery = %v, %v", repositories, err)
	}
	repositories, err = discover(t.Context(), subdirectory)
	if err != nil || len(repositories) != 1 || !samePath(repositories[0].path, linked) {
		t.Fatalf("linked discovery = %v, %v", repositories, err)
	}
}

func TestPullAndMain(t *testing.T) {
	_, _, upstream, repo := fixture(t)
	write(t, filepath.Join(repo.path, "local"), "keep")
	write(t, filepath.Join(upstream, "shared"), "upstream")
	gitTest(t, upstream, "commit", "-am", "Update upstream")
	gitTest(t, upstream, "push")
	pulled := pull(t.Context(), repo, false)
	if pulled.status != ok || pulled.detail != "1 new commit" {
		t.Fatalf("pull = %+v", pulled)
	}
	if status := gitTest(t, repo.path, "status", "--porcelain"); status != "?? local" {
		t.Fatalf("status after pull = %q", status)
	}
	if main := switchToDefault(t.Context(), repo, false); main.status != skipped {
		t.Fatalf("dirty main = %+v", main)
	}
	if err := os.Remove(filepath.Join(repo.path, "local")); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo.path, "switch", "-c", "topic")
	main := switchToDefault(t.Context(), repo, false)
	if main.status != ok || main.branch != "stable" {
		t.Fatalf("clean main = %+v", main)
	}
	gitTest(t, repo.path, "switch", "-c", "local-only")
	gitTest(t, repo.path, "branch", "-D", "stable")
	if main := switchToDefault(t.Context(), repo, false); main.status != ok || main.branch != "stable" {
		t.Fatalf("main with missing local default = %+v", main)
	}
	write(t, filepath.Join(repo.path, "shared"), "local commit")
	gitTest(t, repo.path, "commit", "-am", "Local work")
	local := gitTest(t, repo.path, "rev-parse", "HEAD")
	write(t, filepath.Join(upstream, "shared"), "different upstream commit")
	gitTest(t, upstream, "commit", "-am", "Second upstream update")
	gitTest(t, upstream, "push")
	if pulled := pull(t.Context(), repo, false); pulled.status != failed {
		t.Fatalf("divergent pull = %+v", pulled)
	}
	if main := switchToDefault(t.Context(), repo, false); main.status != failed {
		t.Fatalf("divergent main = %+v", main)
	}
	if actual := gitTest(t, repo.path, "rev-parse", "HEAD"); actual != local {
		t.Fatalf("local commit changed from %s to %s", local, actual)
	}
}

func TestDiscardBeforeUpdate(t *testing.T) {
	for _, subcommand := range []string{"pull", "main"} {
		t.Run(subcommand, func(t *testing.T) {
			_, _, upstream, repo := fixture(t)
			t.Chdir(repo.path)
			initial := gitTest(t, repo.path, "rev-parse", "HEAD")
			if subcommand == "main" {
				gitTest(t, repo.path, "switch", "-c", "topic")
				gitTest(t, repo.path, "commit", "--allow-empty", "-m", "Local topic commit")
			}
			current := gitTest(t, repo.path, "rev-parse", "HEAD")
			write(t, filepath.Join(repo.path, "shared"), "staged")
			gitTest(t, repo.path, "add", "shared")
			write(t, filepath.Join(repo.path, "shared"), "unstaged")
			write(t, filepath.Join(repo.path, "new-file"), "untracked")
			write(t, filepath.Join(repo.path, "ignored"), "keep")
			write(t, gitTest(t, repo.path, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude"), "ignored\n")
			write(t, filepath.Join(upstream, "shared"), "upstream")
			write(t, filepath.Join(upstream, "new-file"), "upstream file")
			gitTest(t, upstream, "add", ".")
			gitTest(t, upstream, "commit", "-m", "Update upstream")
			gitTest(t, upstream, "push")

			command := newCommand()
			command.SetArgs([]string{subcommand, "--force"})
			var output bytes.Buffer
			command.SetOut(&output)
			if err := command.ExecuteContext(t.Context()); err != nil {
				t.Fatalf("%v\n%s", err, &output)
			}
			if branch := gitTest(t, repo.path, "branch", "--show-current"); branch != "stable" {
				t.Fatalf("branch = %q", branch)
			}
			if tip := gitTest(t, repo.path, "rev-parse", "HEAD"); tip == initial || tip != gitTest(t, upstream, "rev-parse", "HEAD") {
				t.Fatalf("unexpected fast-forward target %s", tip)
			}
			if status := gitTest(t, repo.path, "status", "--porcelain"); status != "" {
				t.Fatalf("status = %q", status)
			}
			if content, err := os.ReadFile(filepath.Join(repo.path, "ignored")); err != nil || string(content) != "keep" {
				t.Fatalf("ignored file = %q, %v", content, err)
			}
			if subcommand == "main" && gitTest(t, repo.path, "rev-parse", "topic") != current {
				t.Fatal("main changed the topic commit")
			}
		})
	}
}

func TestDiscardWithNoTrackedFiles(t *testing.T) {
	_, _, upstream, repo := fixture(t)
	gitTest(t, upstream, "rm", "shared")
	gitTest(t, upstream, "commit", "-m", "Empty the checkout")
	gitTest(t, upstream, "push")
	gitTest(t, repo.path, "pull", "--ff-only")
	write(t, filepath.Join(repo.path, "local"), "untracked")

	if result := pull(t.Context(), repo, true); result.status != ok {
		t.Fatalf("pull = %+v", result)
	}
	if status := gitTest(t, repo.path, "status", "--porcelain"); status != "" {
		t.Fatalf("status = %q", status)
	}
}

func TestDiscardKeepsEditsWhenUpdateIsUnavailable(t *testing.T) {
	_, _, upstream, repo := fixture(t)
	t.Chdir(repo.path)
	gitTest(t, repo.path, "commit", "--allow-empty", "-m", "Local commit")
	gitTest(t, upstream, "commit", "--allow-empty", "-m", "Upstream commit")
	gitTest(t, upstream, "push")
	write(t, filepath.Join(repo.path, "shared"), "keep")
	write(t, filepath.Join(repo.path, "untracked"), "keep")

	for _, reason := range []string{"diverged, 1 to push and 1 to pull", "does not appear to be a git repository"} {
		if reason != "diverged, 1 to push and 1 to pull" {
			gitTest(t, repo.path, "remote", "set-url", "origin", filepath.Join(repo.path, "missing.git"))
		}
		for _, subcommand := range []string{"pull", "main"} {
			command := newCommand()
			command.SetArgs([]string{subcommand, "--force"})
			var output bytes.Buffer
			command.SetOut(&output)
			if err := command.ExecuteContext(t.Context()); err != errFailed || !strings.Contains(output.String(), reason) {
				t.Fatalf("%s = %v\n%s", subcommand, err, &output)
			}
			for _, name := range []string{"shared", "untracked"} {
				content, err := os.ReadFile(filepath.Join(repo.path, name))
				if err != nil || string(content) != "keep" {
					t.Fatalf("%s changed %s to %q, %v", subcommand, name, content, err)
				}
			}
		}
	}
}

func TestPrunePreviewDeleteAndForce(t *testing.T) {
	workspace, _, upstream, repo := fixture(t)
	gitTest(t, upstream, "branch", "stale")
	gitTest(t, upstream, "push", "origin", "stale")
	gitTest(t, repo.path, "fetch", "origin")
	gitTest(t, upstream, "push", "origin", "--delete", "stale")
	gitTest(t, repo.path, "update-ref", "refs/tags/local", "HEAD")
	gitTest(t, repo.path, "config", "--add", "remote.origin.fetch", "refs/tags/*:refs/tags/*")
	linked := make(map[string]string)
	for _, branch := range []string{"clean", "dirty", "unmerged", "invocation", "locked", "ignored"} {
		linked[branch] = filepath.Join(workspace, branch)
		gitTest(t, repo.path, "worktree", "add", "-b", branch, linked[branch], "stable")
	}
	gitTest(t, repo.path, "worktree", "lock", linked["locked"])
	write(t, filepath.Join(linked["dirty"], "draft"), "uncommitted")
	write(t, filepath.Join(linked["ignored"], "ignored"), "untracked and ignored")
	write(t, gitTest(t, repo.path, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude"), "ignored\n")
	write(t, filepath.Join(linked["unmerged"], "unique"), "unmerged")
	gitTest(t, linked["unmerged"], "add", ".")
	gitTest(t, linked["unmerged"], "commit", "-m", "Unmerged")
	write(t, filepath.Join(upstream, "new-default-file"), "new remote default tip")
	gitTest(t, upstream, "add", ".")
	gitTest(t, upstream, "commit", "-m", "Advance stable independently")
	gitTest(t, upstream, "push")
	remoteTip := gitTest(t, upstream, "rev-parse", "HEAD")
	originalRefs := gitTest(t, repo.path, "show-ref")
	target := repository{path: linked["invocation"], name: "invocation"}
	preview := prune(t.Context(), target, pruneOptions{}, githubMerged)
	if preview.status != ok || !slices.Contains(preview.cleanups, cleanup{action: removable, name: "origin/stale", reason: "Deleted on the remote"}) {
		t.Fatalf("prune preview = %+v", preview)
	}
	if refs := gitTest(t, repo.path, "show-ref"); refs != originalRefs {
		t.Fatalf("preview changed references: %s", refs)
	}
	if _, err := git(t.Context(), repo.path, "cat-file", "-e", remoteTip); err == nil {
		t.Fatal("preview wrote remote objects to the repository")
	}
	gitTest(t, repo.path, "show-ref", "--verify", "refs/remotes/origin/stale")
	for _, path := range linked {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	applied := prune(t.Context(), target, pruneOptions{deleteItems: true}, githubMerged)
	if applied.status != ok {
		t.Fatalf("prune --delete = %+v", applied)
	}
	assertRemoved(t, repo.path, "clean", linked["clean"])
	gitTest(t, repo.path, "show-ref", "--verify", "refs/tags/local")
	if _, err := git(t.Context(), repo.path, "show-ref", "--exists", "refs/remotes/origin/stale"); !exitStatus(err, 2) {
		t.Fatalf("stale ref retained: %v", err)
	}
	for _, branch := range []string{"dirty", "ignored"} {
		if _, err := os.Stat(linked[branch]); err != nil {
			t.Fatal(err)
		}
	}
	forced := prune(t.Context(), target, pruneOptions{deleteItems: true, force: true}, githubMerged)
	if forced.status != ok {
		t.Fatalf("prune --delete --force = %+v", forced)
	}
	for _, branch := range []string{"dirty", "ignored"} {
		assertRemoved(t, repo.path, branch, linked[branch])
	}
	for _, branch := range []string{"invocation", "locked", "unmerged"} {
		if _, err := os.Stat(linked[branch]); err != nil {
			t.Fatal(err)
		}
		gitTest(t, repo.path, "show-ref", "--verify", "refs/heads/"+branch)
	}
}

func assertRemoved(t *testing.T, primary, branch, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("worktree %s remains: %v", branch, err)
	}
	if _, err := git(t.Context(), primary, "show-ref", "--exists", "refs/heads/"+branch); !exitStatus(err, 2) {
		t.Fatalf("branch %s remains: %v", branch, err)
	}
}

func TestSquashProofRejectsLaterPushAndUnrelatedFork(t *testing.T) {
	_, _, upstream, repo := fixture(t)
	gitTest(t, repo.path, "switch", "-c", "topic")
	write(t, filepath.Join(repo.path, "feature"), "original change")
	gitTest(t, repo.path, "add", ".")
	gitTest(t, repo.path, "commit", "-m", "Feature")
	original := gitTest(t, repo.path, "rev-parse", "HEAD")
	gitTest(t, repo.path, "push", "-u", "origin", "topic")
	gitTest(t, upstream, "fetch", "origin")
	gitTest(t, upstream, "merge", "--squash", "origin/topic")
	gitTest(t, upstream, "commit", "-m", "Squash feature")
	gitTest(t, upstream, "push")
	gitTest(t, repo.path, "fetch", "origin")
	head := remoteHead{branch: "stable", tip: gitTest(t, repo.path, "rev-parse", "origin/stable")}
	gitTest(t, repo.path, "remote", "set-url", "origin", "https://github.com/example/project.git")
	write(t, filepath.Join(repo.path, "new-work"), "later work")
	gitTest(t, repo.path, "add", ".")
	gitTest(t, repo.path, "commit", "--date", "now", "-m", "Later commit")
	later := gitTest(t, repo.path, "rev-parse", "HEAD")

	github := mkdir(t, filepath.Join(t.TempDir(), "bin"))
	t.Setenv("PATH", github+string(os.PathListSeparator)+os.Getenv("PATH"))
	write(t, filepath.Join(github, "gh"), "#!/bin/sh\nprintf '%s' \"$REPOS_TEST_PULLS\"\n")
	if err := os.Chmod(filepath.Join(github, "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("gh"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, tip, reported, source string
		want                        bool
	}{
		{"merged original", original, original, "example/project", true},
		{"new tip against original merge", later, original, "example/project", false},
		{"reported head changed after merge", later, later, "example/project", false},
		{"same branch from fork", original, original, "someone/project", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("REPOS_TEST_PULLS", `[[{"merged_at":"`+gitTest(t, repo.path, "show", "-s", "--format=%cI", original)+`","merge_commit_sha":"`+head.tip+
				`","head":{"ref":"topic","sha":"`+test.reported+`","repo":{"full_name":"`+test.source+
				`"}},"base":{"ref":"stable","repo":{"full_name":"example/project"}}}]]`)
			tree := worktree{tip: test.tip, branch: "topic"}
			proof, err := newEvidence(t.Context(), repo.path, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if got := githubMerged(t.Context(), repo.path, "origin", head, tree, proof); got != test.want {
				t.Errorf("verified = %t, want %t", got, test.want)
			}
		})
	}
}
