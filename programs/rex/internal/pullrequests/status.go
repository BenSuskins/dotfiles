package pullrequests

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

type pullStatus struct {
	ID             string
	ReviewDecision string
	Mergeable      string
	Commits        struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup *struct {
					State string
				}
			}
		}
	}
}

// Batch the head check rollup and review decision for the PRs already returned
// by search. Results are keyed by node ID to preserve the original list order.
func loadStatuses(ctx context.Context, request githubRequest, ids []string) (map[string]pullStatus, bool) {
	states := make(map[string]pullStatus, len(ids))
	partial := false
	for batch := range slices.Chunk(ids, 50) {
		if ctx.Err() != nil {
			break
		}
		var literals []string
		for _, id := range batch {
			literal, _ := json.Marshal(id)
			literals = append(literals, string(literal))
		}
		query := `query { nodes(ids: [` + strings.Join(literals, ",") + `]) {
			... on PullRequest {
				id
				reviewDecision
				mergeable
				commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }
			}
		} }`
		var response struct {
			Data struct {
				Nodes []pullStatus
			}
		}
		// GitHub may return data alongside GraphQL errors.
		output, err := request(ctx, "api", "--hostname", "github.com", "graphql", "-f", "query="+query)
		partial = partial || err != nil
		if err := json.Unmarshal(output, &response); err != nil {
			continue
		}
		for _, node := range response.Data.Nodes {
			if node.ID != "" && slices.Contains(batch, node.ID) {
				states[node.ID] = node
			}
		}
	}
	return states, partial
}

func (status pullStatus) badges(draft bool) []sdk.Badge {
	state := ""
	if len(status.Commits.Nodes) > 0 {
		if rollup := status.Commits.Nodes[0].Commit.StatusCheckRollup; rollup != nil {
			state = rollup.State
		}
	}

	ci := sdk.Badge{Label: "CI unknown"}
	if len(status.Commits.Nodes) > 0 && status.Commits.Nodes[0].Commit.StatusCheckRollup == nil {
		ci.Label = "No CI"
	}
	switch state {
	case "SUCCESS":
		ci = sdk.Badge{Label: "CI passed", Tone: sdk.Positive}
	case "FAILURE", "ERROR":
		ci = sdk.Badge{Label: "CI failed", Tone: sdk.Negative}
	case "EXPECTED", "PENDING":
		ci = sdk.Badge{Label: "CI pending", Tone: sdk.Warning}
	}

	badges := []sdk.Badge{ci}
	if status.Mergeable == "CONFLICTING" {
		badges = append(badges, sdk.Badge{Label: "Merge conflicts", Tone: sdk.Negative})
	}
	review := reviewBadge(status.ReviewDecision)
	if review.Label == "" {
		switch {
		case draft:
			return badges
		case status.ID == "":
			review.Label = "Review unknown"
		default:
			review.Label = "No review decision"
		}
	}
	return append(badges, review)
}

func reviewBadge(state string) sdk.Badge {
	switch state {
	case "APPROVED":
		return sdk.Badge{Label: "Approved", Tone: sdk.Positive}
	case "CHANGES_REQUESTED":
		return sdk.Badge{Label: "Changes requested", Tone: sdk.Negative}
	case "REVIEW_REQUIRED":
		return sdk.Badge{Label: "Review required", Tone: sdk.Informational}
	case "COMMENTED":
		return sdk.Badge{Label: "Commented", Tone: sdk.Informational}
	case "DISMISSED":
		return sdk.Badge{Label: "Dismissed", Tone: sdk.Neutral}
	case "":
		return sdk.Badge{}
	default:
		return sdk.Badge{Label: strings.ReplaceAll(state, "_", " ")}
	}
}

func checkBadge(state string) sdk.Badge {
	switch state {
	case "SUCCESS":
		return sdk.Badge{Label: "Passed", Tone: sdk.Positive}
	case "FAILURE", "ERROR", "STARTUP_FAILURE":
		return sdk.Badge{Label: "Failed", Tone: sdk.Negative}
	case "TIMED_OUT":
		return sdk.Badge{Label: "Timed out", Tone: sdk.Negative}
	case "ACTION_REQUIRED", "STALE":
		return sdk.Badge{Label: "Needs attention", Tone: sdk.Warning}
	case "PENDING", "EXPECTED", "QUEUED", "WAITING", "REQUESTED":
		return sdk.Badge{Label: "Pending", Tone: sdk.Warning}
	case "IN_PROGRESS":
		return sdk.Badge{Label: "Running", Tone: sdk.Informational}
	case "SKIPPED":
		return sdk.Badge{Label: "Skipped", Tone: sdk.Neutral}
	case "CANCELLED":
		return sdk.Badge{Label: "Cancelled", Tone: sdk.Neutral}
	case "NEUTRAL":
		return sdk.Badge{Label: "Neutral", Tone: sdk.Neutral}
	case "":
		return sdk.Badge{Label: "Unknown"}
	default:
		return sdk.Badge{Label: strings.ReplaceAll(state, "_", " ")}
	}
}
