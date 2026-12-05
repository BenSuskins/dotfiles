package pullrequests_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/programs/repos/internal/pullrequests"
)

func TestSnapshotUsesActiveCredentialAndKeepsLastCompleteList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("FIXTURE_TOKEN", "first-fixture-token")
	const script = `#!/bin/sh
case "$*" in
  "auth token --hostname github.com"*) printf '%s\n' "$FIXTURE_TOKEN"; exit ;;
esac
[ "$GH_TOKEN" = "$FIXTURE_TOKEN" ] || exit 5
case "$*" in
  "api --hostname github.com user --jq .login") echo octocat ;;
  *"search/issues"*"author:octocat"*)
    if [ "$FIXTURE_SEARCH" = fail ]; then echo 'fixture offline' >&2; exit 1; fi
    echo '[{"total_count":1,"items":[{"title":"Private fixture PR","number":42,"node_id":"fixture-pr","repository_url":"https://api.github.com/repos/team/service","html_url":"https://github.com/team/service/pull/42"}]}]' ;;
  *"api --hostname github.com graphql"*)
    echo '{"data":{"nodes":[{"id":"fixture-pr","reviewDecision":"APPROVED"}]}}'
    if [ "$FIXTURE_STATUS" = partial ]; then exit 1; fi ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var timings bytes.Buffer
	plugin := pullrequests.NewGitHub(slog.New(slog.NewTextHandler(&timings, nil)))
	cold := plugin.PrepareList(t.Context())
	if cold.Saved != nil || cold.Scope == "" {
		t.Fatal("expected a credential and no snapshot on first open")
	}
	list, scope, err := cold.Load(t.Context())
	if err != nil || scope != cold.Scope || list.UpdatedAt.IsZero() || len(list.Items) != 1 {
		t.Fatalf("cold refresh did not load and timestamp the PR list: %v", err)
	}

	reopened := pullrequests.NewGitHub(nil).PrepareList(t.Context())
	if reopened.Saved == nil || len(reopened.Saved.Items) != 1 || !reopened.Saved.UpdatedAt.Equal(list.UpdatedAt) {
		t.Fatal("a new dashboard did not load the saved list")
	}
	cacheDirectory, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cacheDirectory, "repos", "pull-requests-v1.json")
	fileInfo, err := os.Stat(path)
	if err != nil || fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("snapshot is missing or has unexpected permissions: %v", err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || bytes.Contains(saved, []byte("first-fixture-token")) {
		t.Fatalf("snapshot is unreadable or contains a credential: %v", err)
	}

	t.Setenv("FIXTURE_STATUS", "partial")
	partial, _, err := reopened.Load(t.Context())
	if err != nil || len(partial.Items) != 1 || !partial.UpdatedAt.IsZero() {
		t.Fatalf("partial status data should remain usable without marking it fresh: %v", err)
	}
	t.Setenv("FIXTURE_SEARCH", "fail")
	if _, _, err := reopened.Load(t.Context()); err == nil {
		t.Fatal("expected a failed refresh")
	}
	afterFailure, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(afterFailure, saved) {
		t.Fatalf("partial or failed refresh replaced the last complete snapshot: %v", err)
	}

	t.Setenv("FIXTURE_TOKEN", "other-fixture-token")
	if other := plugin.PrepareList(t.Context()); other.Scope == cold.Scope || other.Saved != nil {
		t.Fatal("a different credential could see the original snapshot")
	}
	t.Setenv("FIXTURE_TOKEN", "")
	if missing := plugin.PrepareList(t.Context()); missing.Scope != "" || missing.Saved != nil {
		t.Fatal("an unknown credential could see the original snapshot")
	}

	for _, stage := range []string{"Local snapshot miss", "GitHub account lookup", "GitHub PR search", "GitHub CI and review status", "Fresh rows ready"} {
		if !strings.Contains(timings.String(), stage) {
			t.Errorf("missing timing for %s", stage)
		}
	}
	for _, private := range []string{"first-fixture-token", "octocat", "Private fixture PR"} {
		if strings.Contains(timings.String(), private) {
			t.Fatal("timings include private data")
		}
	}
}
