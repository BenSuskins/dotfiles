// Package linear reads the signed-in person's issues from Linear, and moves them
// to another workflow state. It changes nothing else there.
package linear

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

const (
	endpoint = "https://api.linear.app/graphql"
	// KeychainService names the keychain item that holds the API key.
	KeychainService = "rex-linear"
	pageSize        = 50 // Keeps one query far below Linear's complexity limit.
	maxPages        = 4
)

// ErrNoKey means that no API key is set up on this machine.
var ErrNoKey = errors.New("no Linear API key")

// ErrForbidden means that the key or the person may not do this.
var ErrForbidden = errors.New("Linear does not allow this")

// Client sends requests with one API key.
type Client struct {
	Key      string
	Endpoint string // Empty for Linear itself.
}

// FindKey returns LINEAR_API_KEY, or the key in the macOS keychain. It returns
// an empty string if there is neither.
func FindKey(ctx context.Context) string {
	if key := strings.TrimSpace(os.Getenv("LINEAR_API_KEY")); key != "" {
		return key
	}
	output, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", KeychainService, "-w").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

// Issue is an issue that is assigned to the person.
type Issue struct {
	Identifier    string
	Title         string
	URL           string
	BranchName    string
	Priority      int // 1 is urgent and 4 is low. 0 is none.
	PriorityLabel string
	DueDate       string // YYYY-MM-DD, or empty.
	State         State
	Cycle         *struct{ IsFuture bool }
	Attachments   struct {
		Nodes []Attachment
	}
	InverseRelations struct {
		Nodes []struct {
			Type  string
			Issue struct {
				Identifier string
				State      State
			}
		}
	}
}

// State is a workflow state. Teams choose the name, and Linear sets the type:
// triage, backlog, unstarted, started, completed, canceled or duplicate.
type State struct {
	ID, Name, Type string
	Position       float64 // The order among states of the same type.
}

// The order that work goes through.
var stateTypes = []string{"triage", "backlog", "unstarted", "started", "completed", "canceled", "duplicate"}

func (state State) typeOrder() int { return slices.Index(stateTypes, state.Type) }

// Order sorts states as text, across teams.
func (state State) Order() string {
	return fmt.Sprintf("%d %012.4f", state.typeOrder(), state.Position)
}

// Attachment is a link on an issue, such as its pull request.
type Attachment struct{ Title, URL string }

// Blockers returns the open issues that block this one.
func (issue Issue) Blockers() []string {
	var blockers []string
	for _, relation := range issue.InverseRelations.Nodes {
		switch relation.Issue.State.Type {
		case "completed", "canceled", "duplicate":
			continue
		}
		if relation.Type == "blocks" {
			blockers = append(blockers, relation.Issue.Identifier)
		}
	}
	return blockers
}

const issuesQuery = `query Today($after: String, $size: Int!, $today: TimelessDateOrDuration!) {
	viewer {
		assignedIssues(first: $size, after: $after, filter: { or: [
			{ state: { type: { in: ["started", "unstarted"] } } }
			{ state: { type: { in: ["triage", "backlog"] } }, dueDate: { lte: $today } }
			{ state: { type: { eq: "completed" } }, completedAt: { gte: "-P7D" } }
		] }) {
			pageInfo { hasNextPage endCursor }
			nodes {
				identifier title url branchName priority priorityLabel dueDate
				state { name type position }
				cycle { isFuture }
				attachments(first: 10) { nodes { title url } }
				inverseRelations(first: 10) { nodes { type issue { identifier state { name type } } } }
			}
		}
	}
}`

// Issues returns the started and planned issues, any other open issue that is
// due by today, and what was completed in the last seven days. The second result is true if there are more.
func (client Client) Issues(ctx context.Context, today time.Time) ([]Issue, bool, error) {
	var issues []Issue
	var after *string
	for range maxPages {
		var data struct {
			Viewer struct {
				AssignedIssues struct {
					PageInfo struct {
						HasNextPage bool
						EndCursor   *string
					}
					Nodes []Issue
				}
			}
		}
		variables := map[string]any{"after": after, "size": pageSize, "today": today.Format(time.DateOnly)}
		if err := client.query(ctx, issuesQuery, variables, &data); err != nil {
			return nil, false, err
		}
		page := data.Viewer.AssignedIssues
		issues = append(issues, page.Nodes...)
		if !page.PageInfo.HasNextPage {
			return issues, false, nil
		}
		after = page.PageInfo.EndCursor
	}
	return issues, true, nil
}

// Details is the text of an issue and what people said about it.
type Details struct {
	Identifier  string
	Title       string
	URL         string
	BranchName  string
	Description string
	State       State
	Project     *struct{ Name string }
	Attachments struct{ Nodes []Attachment }
	Comments    struct {
		PageInfo struct{ HasNextPage bool }
		Nodes    []Comment
	}
}

// Comment is one message on an issue. User is nil for integrations.
type Comment struct {
	Body      string
	CreatedAt time.Time
	User      *struct{ DisplayName string }
}

// Author returns the name of the person, or Integration.
func (comment Comment) Author() string {
	if comment.User == nil {
		return "Integration"
	}
	return comment.User.DisplayName
}

// SortedComments returns the oldest comment first.
func (details Details) SortedComments() []Comment {
	comments := slices.Clone(details.Comments.Nodes)
	slices.SortStableFunc(comments, func(a, b Comment) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return comments
}

const detailsQuery = `query Details($id: String!) {
	issue(id: $id) {
		identifier title url branchName description
		state { name type }
		project { name }
		attachments(first: 20) { nodes { title url } }
		comments(first: 50) { pageInfo { hasNextPage } nodes { body createdAt user { displayName } } }
	}
}`

// Details loads the issue with this Linear link.
func (client Client) Details(ctx context.Context, link string) (Details, error) {
	identifier, err := IdentifierOf(link)
	if err != nil {
		return Details{}, err
	}
	var data struct{ Issue Details }
	err = client.query(ctx, detailsQuery, map[string]any{"id": identifier}, &data)
	return data.Issue, err
}

// States returns the workflow states of the issue's team in their order, and the
// ID of the state that the issue is in.
func (client Client) States(ctx context.Context, link string) ([]State, string, error) {
	identifier, err := IdentifierOf(link)
	if err != nil {
		return nil, "", err
	}
	var data struct {
		Issue struct {
			State State
			Team  struct{ States struct{ Nodes []State } }
		}
	}
	const query = `query States($id: String!) {
		issue(id: $id) {
			state { id }
			team { states(first: 100) { nodes { id name type position } } }
		}
	}`
	if err := client.query(ctx, query, map[string]any{"id": identifier}, &data); err != nil {
		return nil, "", err
	}
	states := data.Issue.Team.States.Nodes
	slices.SortStableFunc(states, func(a, b State) int {
		return cmp.Or(cmp.Compare(a.typeOrder(), b.typeOrder()), cmp.Compare(a.Position, b.Position))
	})
	return states, data.Issue.State.ID, nil
}

// Move puts the issue in a workflow state of its team, and returns that state.
func (client Client) Move(ctx context.Context, link, stateID string) (State, error) {
	identifier, err := IdentifierOf(link)
	if err != nil {
		return State{}, err
	}
	var data struct {
		IssueUpdate struct {
			Success bool
			Issue   struct{ State State }
		}
	}
	const query = `mutation Move($id: String!, $state: String!) {
		issueUpdate(id: $id, input: { stateId: $state }) {
			success
			issue { state { id name type position } }
		}
	}`
	if err := client.query(ctx, query, map[string]any{"id": identifier, "state": stateID}, &data); err != nil {
		return State{}, err
	}
	if !data.IssueUpdate.Success {
		return State{}, errors.New("Linear did not move the issue")
	}
	return data.IssueUpdate.Issue.State, nil
}

// IsIssue reports whether a link leads to a Linear issue.
func IsIssue(link string) bool {
	_, err := IdentifierOf(link)
	return err == nil
}

// IdentifierOf finds ENG-12 in https://linear.app/team/issue/ENG-12/fix-retry.
func IdentifierOf(link string) (string, error) {
	address, err := url.Parse(link)
	if err == nil && address.Scheme == "https" && address.Host == "linear.app" {
		parts := strings.Split(strings.Trim(address.Path, "/"), "/")
		if len(parts) >= 3 && parts[1] == "issue" && parts[2] != "" {
			return parts[2], nil
		}
	}
	return "", errors.New("this is not a link to a Linear issue")
}

func (client Client) query(ctx context.Context, query string, variables map[string]any, destination any) error {
	if client.Key == "" {
		return ErrNoKey
	}
	address := client.Endpoint
	if address == "" {
		address = endpoint
	}
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", client.Key) // Personal keys take no "Bearer".
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	contents, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err != nil {
		return err
	}
	var result struct {
		Data   json.RawMessage
		Errors []struct {
			Message    string
			Extensions struct{ Code, Type string }
		}
	}
	decodeError := json.Unmarshal(contents, &result)
	// The API documents code, and Linear's own client goes by type.
	code, kind := "", ""
	if len(result.Errors) > 0 {
		code, kind = result.Errors[0].Extensions.Code, strings.ToLower(result.Errors[0].Extensions.Type)
	}
	switch {
	case response.StatusCode == http.StatusForbidden || code == "FORBIDDEN" || kind == "forbidden":
		if len(result.Errors) > 0 {
			return fmt.Errorf("%w: %s", ErrForbidden, result.Errors[0].Message)
		}
		return ErrForbidden
	case response.StatusCode == http.StatusUnauthorized || code == "AUTHENTICATION_ERROR" || kind == "authentication error":
		return errors.New("Linear rejected the API key")
	case response.StatusCode == http.StatusTooManyRequests || code == "RATELIMITED" || kind == "ratelimited":
		return errors.New("Linear's rate limit is used up, try again later")
	case len(result.Errors) > 0:
		return errors.New(result.Errors[0].Message)
	case response.StatusCode != http.StatusOK:
		return fmt.Errorf("Linear returned %s", response.Status)
	case decodeError != nil:
		return fmt.Errorf("decode Linear response: %w", decodeError)
	}
	if err := json.Unmarshal(result.Data, destination); err != nil {
		return fmt.Errorf("decode Linear response: %w", err)
	}
	return nil
}
