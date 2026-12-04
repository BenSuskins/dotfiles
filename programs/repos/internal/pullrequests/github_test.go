package pullrequests_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/repos/internal/links"
	"github.com/BenSuskins/dotfiles/repos/internal/pullrequests"
)

func TestGitHubPluginListsAndLoadsSelectedPullRequest(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  "api --hostname github.com user --jq .login") echo octocat ;;
  *"search/issues"*"author:octocat"*)
    echo '[{"total_count":2,"incomplete_results":true,"items":[{"title":"Fix retry","node_id":"PR_fixture","number":42,"repository_url":"https://api.github.com/repos/team/service","html_url":"https://github.com/team/service/pull/42","draft":true}]}]' ;;
  *"api graphql"*"ids[]=PR_fixture"*)
    echo '{"data":{"nodes":[{"id":"PR_fixture","reviewDecision":"CHANGES_REQUESTED","commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"PENDING"}}}]}}]}}' ;;
  "pr view https://github.com/team/service/pull/42 --json "*)
    echo '{"body":"Improve retry","isDraft":true,"reviewDecision":"REVIEW_REQUIRED","statusCheckRollup":[{"name":"Go tests","status":"COMPLETED","conclusion":"SUCCESS"}]}' ;;
  *"/pulls/42/files"*) echo '[[{"filename":"server.go"}],[{"filename":"worker.go"}]]' ;;
  *"/issues/42/comments"*) echo '[[{"user":{"login":"octocat"},"body":"Ready for feedback","created_at":"2026-12-04T12:00:00Z"}]]' ;;
  *"/pulls/42/reviews"*) echo '[[{"user":{"login":"reviewer"},"state":"APPROVED","submitted_at":"2026-12-04T12:01:00Z"}]]' ;;
  *"/pulls/42/comments"*) echo '[[{"user":{"login":"reviewer"},"body":"Looks good","path":"server.go","created_at":"2026-12-04T12:02:00Z"}]]' ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	plugin := pullrequests.GitHub{}
	list, err := plugin.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Notice == "" {
		t.Fatalf("unexpected search result: %+v", list)
	}
	wantLabels := []links.Label{
		{Text: "team/service", Tone: links.ToneInformation},
		{Text: "CI pending", Tone: links.ToneCaution},
		{Text: "Changes requested", Tone: links.ToneNegative},
	}
	for index, want := range wantLabels {
		if got := list.Items[0].Metadata; len(got) != len(wantLabels) || got[index] != want {
			t.Fatalf("expected %v, got %v", wantLabels, got)
		}
	}
	sections, err := plugin.Details(t.Context(), list.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var details strings.Builder
	for _, section := range sections {
		details.WriteString(section.Text + "\n")
	}
	for _, want := range []string{"Improve retry", "Go tests", "worker.go", "Ready for feedback", "APPROVED", "Looks good"} {
		if !strings.Contains(details.String(), want) {
			t.Errorf("missing %q in details:\n%s", want, details.String())
		}
	}
}
