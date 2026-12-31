package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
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

type fakeSource struct{ err error }

func (source fakeSource) List(context.Context) (sdk.List, error) { return sdk.List{}, source.err }

func (source fakeSource) PrepareList(context.Context) sdk.ListRefresh {
	return sdk.ListRefresh{Load: func(context.Context) (sdk.List, string, error) {
		return sdk.List{Items: []sdk.Item{{
			Title: "Fix retry", URL: "https://github.com/team/service/pull/42",
			Statuses: []sdk.Badge{{Label: "CI passed", Tone: sdk.Positive}},
			Badge:    sdk.Badge{Label: "Draft"},
		}}}, "", source.err
	}}
}

func (source fakeSource) Details(context.Context, sdk.Item) ([]sdk.Section, error) {
	return []sdk.Section{{Title: "Overview", Entries: []sdk.DetailEntry{
		{Text: "Improve **retry**", Format: sdk.Markdown},
	}}}, source.err
}

func TestWriteJSON(t *testing.T) {
	tests := []struct {
		request jsonRequest
		want    string
	}{
		{jsonRequest{kind: "saved"}, `"items":[]`},
		{jsonRequest{kind: "list"}, `"badges":[{"label":"CI passed","tone":"positive"},{"label":"Draft","tone":"neutral"}]`},
		{jsonRequest{kind: "details", url: "https://github.com/team/service/pull/42"}, `"text":"Improve retry"`},
	}
	for _, test := range tests {
		var output bytes.Buffer
		if err := writeJSON(t.Context(), &output, fakeSource{}, test.request); err != nil {
			t.Fatal(err)
		}
		if !json.Valid(output.Bytes()) || !strings.Contains(output.String(), test.want) {
			t.Errorf("%s output = %s, want %s", test.request.kind, output.String(), test.want)
		}
	}
	for _, request := range []jsonRequest{{kind: "details"}, {kind: "other"}, {kind: "list"}} {
		var output bytes.Buffer
		if err := writeJSON(t.Context(), &output, fakeSource{err: errors.New("offline")}, request); err == nil || output.Len() > 0 {
			t.Errorf("%s should fail without output, got %q, %v", request.kind, output.String(), err)
		}
	}
}
