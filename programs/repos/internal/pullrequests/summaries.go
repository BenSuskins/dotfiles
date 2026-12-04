package pullrequests

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/BenSuskins/dotfiles/repos/internal/links"
)

const summaryQuery = `query($ids: [ID!]!) {
  nodes(ids: $ids) {
    ... on PullRequest {
      id
      reviewDecision
      commits(last: 1) {
        nodes { commit { statusCheckRollup { state } } }
      }
    }
  }
}`

type summary struct {
	ID             string
	ReviewDecision string
	Commits        struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup *struct{ State string }
			}
		}
	}
}

func loadSummaries(ctx context.Context, ids []string) map[string]summary {
	results := make(map[string]summary, len(ids))
	for batch := range slices.Chunk(ids, 50) {
		arguments := []string{"api", "graphql", "--hostname", "github.com", "-f", "query=" + summaryQuery}
		for _, id := range batch {
			arguments = append(arguments, "-f", "ids[]="+id)
		}
		var response struct {
			Data struct {
				Nodes []summary
			}
		}
		// GraphQL may return useful data alongside errors. Keep the summaries it returned.
		output, err := github(ctx, arguments...)
		if err != nil && len(output) == 0 {
			continue
		}
		if err := json.Unmarshal(output, &response); err != nil {
			continue
		}
		for _, item := range response.Data.Nodes {
			if item.ID != "" {
				results[item.ID] = item
			}
		}
	}
	return results
}

func (item summary) ciLabel() links.Label {
	if len(item.Commits.Nodes) == 1 {
		checks := item.Commits.Nodes[0].Commit.StatusCheckRollup
		if checks == nil {
			return links.Label{Text: "No CI"}
		}
		switch checks.State {
		case "SUCCESS":
			return links.Label{Text: "CI passed", Tone: links.TonePositive}
		case "ERROR", "FAILURE":
			return links.Label{Text: "CI failed", Tone: links.ToneNegative}
		case "EXPECTED", "PENDING":
			return links.Label{Text: "CI pending", Tone: links.ToneCaution}
		}
	}
	return links.Label{Text: "CI unknown"}
}

func (item summary) reviewLabel(draft bool) links.Label {
	switch item.ReviewDecision {
	case "APPROVED":
		return links.Label{Text: "Approved", Tone: links.TonePositive}
	case "CHANGES_REQUESTED":
		return links.Label{Text: "Changes requested", Tone: links.ToneNegative}
	case "REVIEW_REQUIRED":
		return links.Label{Text: "Needs review", Tone: links.ToneCaution}
	}
	if draft {
		return links.Label{Text: "Draft", Tone: links.ToneInformation}
	}
	if item.ID == "" {
		return links.Label{Text: "Review unknown"}
	}
	return links.Label{Text: "No decision"}
}
