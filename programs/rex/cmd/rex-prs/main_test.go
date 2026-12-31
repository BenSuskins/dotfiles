package main

import (
	"testing"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
)

func TestParseOptionsSelectsPullRequestView(t *testing.T) {
	tests := []struct {
		name      string
		arguments []string
		view      pullrequests.View
		title     string
		wantError bool
	}{
		{
			name:  "default view",
			view:  pullrequests.ViewMyPullRequests,
			title: "My open pull requests",
		},
		{
			name:      "review requests",
			arguments: []string{"--view=review-requested"},
			view:      pullrequests.ViewReviewRequests,
			title:     "Pull requests to review",
		},
		{
			name:      "unknown view",
			arguments: []string{"--view=team"},
			wantError: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			view, title, _, err := parseOptions(test.arguments)
			if (err != nil) != test.wantError {
				t.Fatalf("parseOptions() error = %v, want error %t", err, test.wantError)
			}
			if err == nil && (view != test.view || title != test.title) {
				t.Fatalf("parseOptions() = (%v, %q), want (%v, %q)", view, title, test.view, test.title)
			}
		})
	}
}
