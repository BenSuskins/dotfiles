//go:build integration

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPullRequestsCommand(t *testing.T) {
	workspace, _, _, checkout := fixture(t)
	gitTest(t, checkout.path, "remote", "set-url", "origin", "git@github.com:team/project.git")
	gitTest(t, checkout.path, "remote", "add", "other", "https://github.com/team/other.git")
	for _, name := range []string{"empty", "failed", "unsupported", "without-remote"} {
		path := mkdir(t, filepath.Join(workspace, name))
		gitTest(t, path, "init")
		switch name {
		case "empty", "failed":
			gitTest(t, path, "remote", "add", "upstream", "https://github.com/team/"+name+".git")
		case "unsupported":
			gitTest(t, path, "remote", "add", "origin", "https://gitlab.com/team/project.git")
		}
	}

	executable := filepath.Join(t.TempDir(), "gh")
	script := `#!/bin/sh
if [ "$GH_PROMPT_DISABLED" != 1 ] || [ "$1 $2 $3 $4" != "api graphql --hostname github.com" ]; then
  exit 42
fi
page() {
  printf '{"data":{"viewer":{"login":"casey"},"repository":{"pullRequests":{"nodes":[%s],"pageInfo":{"hasNextPage":%s,"endCursor":"next"}}}}}' "$1" "$2"
}
case "$*" in
  *name=project*cursor=next*)
    page '{"number":8,"title":"Try changes","author":{"login":"Casey"},"isDraft":true,"url":"https://github.com/team/project/pull/8"}' false
    ;;
  *name=project*)
    page '{"number":12,"title":"Review changes","author":{"login":"casey"},"mergeable":"CONFLICTING","statusCheckRollup":{"state":"FAILURE"},"url":"https://github.com/team/project/pull/12"},{"number":9,"title":"Not mine","author":{"login":"alex"},"url":"https://github.com/team/project/pull/9"}' true
    ;;
  *name=empty*)
    page '' false
    ;;
  *)
    printf '%s\n' 'GitHub request failed' >&2
    exit 1
    ;;
esac
`
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(executable)+string(os.PathListSeparator)+os.Getenv("PATH"))

	t.Chdir(workspace)
	output, err := executePullRequests(t, "prs", "--jobs", "2")
	if !errors.Is(err, errFailed) {
		t.Fatalf("workspace command error = %v", err)
	}
	for _, expected := range []string{
		"empty", "No open pull requests",
		"failed", "GitHub request failed",
		"unsupported", "origin is not a GitHub repository",
		"without-remote", "no remote",
		"#12 Review changes  CI failed · conflicts  https://github.com/team/project/pull/12",
		"#8 Try changes  Draft  https://github.com/team/project/pull/8",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("workspace output missing %q:\n%s", expected, output)
		}
	}

	if strings.Contains(output, "Not mine") {
		t.Errorf("workspace output has another author's pull request:\n%s", output)
	}

	t.Chdir(mkdir(t, filepath.Join(checkout.path, "nested")))
	output, err = executePullRequests(t, "prs")
	if err != nil || !strings.Contains(output, "#12 Review changes") || strings.Contains(output, "without-remote") {
		t.Fatalf("checkout command = %q, %v", output, err)
	}
	_, err = executePullRequests(t, "prs", "--jobs", "0")
	if err == nil || !strings.Contains(err.Error(), "--jobs must be at least 1") {
		t.Fatalf("invalid jobs error = %v", err)
	}
}

func executePullRequests(t *testing.T, arguments ...string) (string, error) {
	t.Helper()
	var output bytes.Buffer
	command := newCommand()
	command.SetArgs(arguments)
	command.SetOut(&output)
	err := command.ExecuteContext(t.Context())
	return output.String(), err
}
