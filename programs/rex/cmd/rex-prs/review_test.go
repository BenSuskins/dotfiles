package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
)

type fakeReview struct{ submitted *pullrequests.Submission }

func (fakeReview) Files(context.Context, string) (pullrequests.Review, error) {
	return pullrequests.Review{Title: "Fix retry", Files: []pullrequests.ReviewFile{}}, nil
}

func (fakeReview) WholeFile(_ context.Context, _, head, path string) ([]pullrequests.Line, error) {
	return []pullrequests.Line{{Kind: " ", New: 1, Text: []pullrequests.Span{{path + "@" + head, "name"}}}}, nil
}

func (fakeReview) Checkout(context.Context, string, string) (string, error) { return "/clone", nil }

func (source fakeReview) Submit(_ context.Context, _ string, submission pullrequests.Submission) error {
	*source.submitted = submission
	return nil
}

func TestWriteReview(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	const url = "https://github.com/team/service/pull/42"
	tests := []struct {
		request jsonRequest
		input   string
		want    string // Empty when the request must fail.
	}{
		{jsonRequest{kind: "files", url: url}, "", `"title":"Fix retry"`},
		{jsonRequest{kind: "file", url: url, head: "abc", path: "a.go"}, "", `"text":[["a.go@abc","name"]]`},
		{jsonRequest{kind: "checkout", url: url}, "", `"directory":"/clone"`},
		{jsonRequest{kind: "progress", url: url}, `{"viewed":{"a.go":"1"},"comments":[]}`, `{}`},
		{jsonRequest{kind: "submit", url: url}, `{"event":"APPROVE"}`, `{}`},
		{jsonRequest{kind: "submit", url: url}, `not JSON`, ""},
		{jsonRequest{kind: "files"}, "", ""},
	}
	var submitted pullrequests.Submission
	for _, test := range tests {
		var output bytes.Buffer
		err := writeReview(t.Context(), strings.NewReader(test.input), &output, fakeReview{&submitted}, test.request)
		if test.want == "" {
			if err == nil || output.Len() > 0 {
				t.Errorf("%+v should fail without output, got %q, %v", test.request, output.String(), err)
			}
		} else if err != nil || !strings.Contains(output.String(), test.want) {
			t.Errorf("%+v = %q, %v, want %q", test.request, output.String(), err, test.want)
		}
	}
	if submitted.Event != "APPROVE" {
		t.Errorf("submitted %+v", submitted)
	}
}
