package pullrequests

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/BenSuskins/dotfiles/programs/repos/rexplugin"
)

type pullStatus struct {
	ID             string
	ReviewDecision string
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

func (status pullStatus) badges(draft bool) []rexplugin.Badge {
	state := ""
	if len(status.Commits.Nodes) > 0 {
		if rollup := status.Commits.Nodes[0].Commit.StatusCheckRollup; rollup != nil {
			state = rollup.State
		}
	}

	ci := rexplugin.Badge{Label: "CI unknown"}
	if len(status.Commits.Nodes) > 0 && status.Commits.Nodes[0].Commit.StatusCheckRollup == nil {
		ci.Label = "No CI"
	}
	switch state {
	case "SUCCESS":
		ci = rexplugin.Badge{Label: "CI passed", Tone: rexplugin.Positive}
	case "FAILURE", "ERROR":
		ci = rexplugin.Badge{Label: "CI failed", Tone: rexplugin.Negative}
	case "EXPECTED", "PENDING":
		ci = rexplugin.Badge{Label: "CI pending", Tone: rexplugin.Warning}
	}

	review := reviewBadge(status.ReviewDecision)
	if review.Label == "" {
		switch {
		case draft:
			return []rexplugin.Badge{ci}
		case status.ID == "":
			review.Label = "Review unknown"
		default:
			review.Label = "No review decision"
		}
	}
	return []rexplugin.Badge{ci, review}
}

func reviewBadge(state string) rexplugin.Badge {
	switch state {
	case "APPROVED":
		return rexplugin.Badge{Label: "Approved", Tone: rexplugin.Positive}
	case "CHANGES_REQUESTED":
		return rexplugin.Badge{Label: "Changes requested", Tone: rexplugin.Negative}
	case "REVIEW_REQUIRED":
		return rexplugin.Badge{Label: "Review required", Tone: rexplugin.Informational}
	case "COMMENTED":
		return rexplugin.Badge{Label: "Commented", Tone: rexplugin.Informational}
	case "DISMISSED":
		return rexplugin.Badge{Label: "Dismissed", Tone: rexplugin.Neutral}
	case "":
		return rexplugin.Badge{}
	default:
		return rexplugin.Badge{Label: strings.ReplaceAll(state, "_", " ")}
	}
}

func checkBadge(state string) rexplugin.Badge {
	switch state {
	case "SUCCESS":
		return rexplugin.Badge{Label: "Passed", Tone: rexplugin.Positive}
	case "FAILURE", "ERROR", "STARTUP_FAILURE":
		return rexplugin.Badge{Label: "Failed", Tone: rexplugin.Negative}
	case "TIMED_OUT":
		return rexplugin.Badge{Label: "Timed out", Tone: rexplugin.Negative}
	case "ACTION_REQUIRED", "STALE":
		return rexplugin.Badge{Label: "Needs attention", Tone: rexplugin.Warning}
	case "PENDING", "EXPECTED", "QUEUED", "WAITING", "REQUESTED":
		return rexplugin.Badge{Label: "Pending", Tone: rexplugin.Warning}
	case "IN_PROGRESS":
		return rexplugin.Badge{Label: "Running", Tone: rexplugin.Informational}
	case "SKIPPED":
		return rexplugin.Badge{Label: "Skipped", Tone: rexplugin.Neutral}
	case "CANCELLED":
		return rexplugin.Badge{Label: "Cancelled", Tone: rexplugin.Neutral}
	case "NEUTRAL":
		return rexplugin.Badge{Label: "Neutral", Tone: rexplugin.Neutral}
	case "":
		return rexplugin.Badge{Label: "Unknown"}
	default:
		return rexplugin.Badge{Label: strings.ReplaceAll(state, "_", " ")}
	}
}
