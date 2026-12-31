package pullrequests

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestStatusBadges(t *testing.T) {
	tests := []struct {
		node  string
		draft bool
		want  []string
	}{
		{`{"id":"1","mergeable":"MERGEABLE","reviewDecision":"APPROVED"}`, false, []string{"CI unknown", "Approved"}},
		{`{"id":"1","mergeable":"UNKNOWN"}`, false, []string{"CI unknown", "No review decision"}},
		{`{"id":"1","mergeable":"CONFLICTING","commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"FAILURE"}}}]}}`, true, []string{"CI failed", "Merge conflicts"}},
	}
	for _, test := range tests {
		var status pullStatus
		if err := json.Unmarshal([]byte(test.node), &status); err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, badge := range status.badges(test.draft) {
			labels = append(labels, badge.Label)
		}
		if !slices.Equal(labels, test.want) {
			t.Errorf("%s gives %q, want %q", test.node, labels, test.want)
		}
	}
}
