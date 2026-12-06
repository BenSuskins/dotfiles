package pullrequests_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

func TestGitHubPluginListsAndLoadsSelectedPullRequest(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  "api --hostname github.com user --jq .login") echo octocat ;;
  *"search/issues"*"author:octocat"*)
    echo '[{"total_count":2,"incomplete_results":true,"items":[{"title":"Fix retry","number":42,"node_id":"fixture-pr","repository_url":"https://api.github.com/repos/team/service","html_url":"https://github.com/team/service/pull/42","draft":true,"updated_at":"2026-12-04T12:00:00Z"}]}]' ;;
  *"api --hostname github.com graphql"*"fixture-pr"*)
    [ "$FIXTURE_GRAPHQL" != fail ] || exit 1
    echo '{"data":{"nodes":[{"id":"fixture-pr","reviewDecision":"APPROVED","commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"SUCCESS"}}}]}}]}}'
    if [ "$FIXTURE_GRAPHQL" = partial ]; then echo "some nodes were unavailable" >&2; exit 1; fi ;;
  "pr view https://github.com/team/service/pull/42 --json "*)
    echo '{"body":"Improve **retry**","isDraft":true,"reviewDecision":"REVIEW_REQUIRED","statusCheckRollup":[{"name":"Go tests","status":"COMPLETED","conclusion":"SUCCESS"}]}' ;;
  *"/pulls/42/files"*) echo '[[{"filename":"server.go"}],[{"filename":"worker.go"}]]' ;;
  *"/issues/42/comments"*) echo '[[{"user":{"login":"octocat"},"body":"Ready for **feedback**","created_at":"2026-12-04T12:00:00Z"}]]' ;;
  *"/pulls/42/reviews"*) echo '[[{"user":{"login":"reviewer"},"state":"APPROVED","submitted_at":"2026-12-04T12:01:00Z"}]]' ;;
  *"/pulls/42/comments"*) echo '[[{"user":{"login":"reviewer"},"body":"Looks **good**","path":"server.go","created_at":"2026-12-04T12:02:00Z"}]]' ;;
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
	if len(list.Items) != 1 || !strings.Contains(list.Items[0].Subtitle, "team/service#42") || list.Notice == "" {
		t.Fatalf("unexpected search result: %+v", list)
	}
	item := list.Items[0]
	if item.Badge.Label != "Draft" || list.Summary != "1 open · 1 draft" || !strings.Contains(item.Subtitle, " · updated ") {
		t.Fatalf("unexpected search result: %+v", list)
	}
	if len(item.Statuses) != 2 || item.Statuses[0].Label != "CI passed" || item.Statuses[1].Label != "Approved" {
		t.Fatalf("unexpected PR status: %+v", item.Statuses)
	}
	sections, err := plugin.Details(t.Context(), list.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var details strings.Builder
	var overviewMarkdown, discussionMarkdown, plainMetadata bool
	for _, section := range sections {
		details.WriteString(section.Text + "\n")
		for _, entry := range section.Entries {
			details.WriteString(entry.Badge.Label + " " + entry.Text + "\n")
			if section.Title == "Overview" && strings.Contains(entry.Text, "Improve ") {
				overviewMarkdown = entry.Format == sdk.Markdown
			}
			if section.Title == "Discussion" {
				if strings.Contains(entry.Text, "Ready for ") || strings.Contains(entry.Text, "Looks ") {
					discussionMarkdown = entry.Format == sdk.Markdown
				}
				if strings.Contains(entry.Text, "reviewer · ") {
					plainMetadata = entry.Format == sdk.PlainText
				}
			}
		}
	}
	for _, want := range []string{"Improve **retry**", "Go tests", "worker.go", "Ready for **feedback**", "Approved reviewer", "Passed Go tests", "Review required", "Looks **good**"} {
		if !strings.Contains(details.String(), want) {
			t.Errorf("missing %q in details:\n%s", want, details.String())
		}
	}
	if !overviewMarkdown || !discussionMarkdown || !plainMetadata {
		t.Fatalf("expected Markdown bodies and plain discussion metadata, got overview=%t discussion=%t metadata=%t", overviewMarkdown, discussionMarkdown, plainMetadata)
	}

	t.Setenv("FIXTURE_GRAPHQL", "partial")
	list, err = plugin.List(t.Context())
	if err != nil || len(list.Items) != 1 || len(list.Items[0].Statuses) != 2 || list.Items[0].Statuses[0].Label != "CI passed" {
		t.Fatalf("expected statuses from a partial GraphQL response: %+v, %v", list, err)
	}

	t.Setenv("FIXTURE_GRAPHQL", "fail")
	list, err = plugin.List(t.Context())
	if err != nil || len(list.Items) != 1 || len(list.Items[0].Statuses) != 1 || list.Items[0].Statuses[0].Label != "CI unknown" ||
		!strings.Contains(list.Notice, "CI and review status unavailable") {
		t.Fatalf("expected search results with a status notice after GraphQL failure: %+v, %v", list, err)
	}
}

func TestGitHubReviewViewListsPullRequestsRequestedFromSignedInUser(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  "api --hostname github.com user --jq .login") echo octocat ;;
  *"search/issues"*"user-review-requested:@me"*)
    echo '[{"total_count":1,"items":[{"title":"Review retry changes","number":84,"node_id":"review-pr","repository_url":"https://api.github.com/repos/team/service","html_url":"https://github.com/team/service/pull/84"}]}]' ;;
  *"search/issues"*"author:octocat"*)
    echo '[{"total_count":1,"items":[{"title":"My own change","number":42,"node_id":"own-pr","repository_url":"https://api.github.com/repos/team/service","html_url":"https://github.com/team/service/pull/42"}]}]' ;;
  *"api --hostname github.com graphql"*"review-pr"*)
    echo '{"data":{"nodes":[{"id":"review-pr","reviewDecision":"REVIEW_REQUIRED"}]}}' ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	plugin := pullrequests.NewGitHub(pullrequests.ViewReviewRequests)
	list, err := plugin.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Title != "Review retry changes" {
		t.Fatalf("review view returned the wrong pull requests: %+v", list.Items)
	}
	if len(list.Items[0].Statuses) < 2 || list.Items[0].Statuses[1].Label != "Review required" {
		t.Fatalf("review status was not included: %+v", list.Items[0].Statuses)
	}
}
