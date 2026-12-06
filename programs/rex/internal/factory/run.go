package factory

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrApproval   = errors.New("the requested revision is not awaiting approval")
	ErrTransition = errors.New("the run cannot make that transition")
)

type Stage string

const (
	Design    Stage = "Design and scope"
	Planning  Stage = "Plan and design architecture"
	Implement Stage = "Implement"
	Review    Stage = "Review"
	Verify    Stage = "Verify"
	Draft     Stage = "Open draft PR"
	Complete  Stage = "Draft PR opened"
)

type DocumentKind string

const (
	Brief DocumentKind = "product brief"
	Plan  DocumentKind = "implementation plan"
)

type Document struct {
	Kind     DocumentKind
	Revision int
	Body     string
	Checks   [][]string
}

type Evidence struct {
	Candidate string
	Details   string
	Passed    bool
}

type Run struct {
	ID             string
	Repository     string
	Remote         string
	Title          string
	Idea           string
	Stage          Stage
	Thread         string
	ReportToken    string
	Worktree       string
	Branch         string
	Documents      []Document
	ApprovedBrief  int
	ApprovedPlan   int
	Question       string
	Blocker        string
	Candidate      string
	RepairAttempts int
	Review         Evidence
	Verification   Evidence
	PR             string
	Updated        time.Time
}

func (run Run) Current(kind DocumentKind) Document {
	for index := len(run.Documents) - 1; index >= 0; index-- {
		if run.Documents[index].Kind == kind {
			return run.Documents[index]
		}
	}
	return Document{}
}

func (run Run) PendingApproval() Document {
	switch {
	case run.Blocker != "" || run.Question != "":
		return Document{}
	case run.Stage == Design && run.ApprovedBrief == 0:
		return run.Current(Brief)
	case run.Stage == Planning && run.ApprovedPlan == 0:
		doc := run.Current(Plan)
		if doc.Revision > run.ApprovedBrief {
			return doc
		}
	}
	return Document{}
}

func (run Run) Attention() string {
	if run.Blocker != "" {
		return run.Blocker
	}
	if run.Question != "" {
		return "Answer the agent's question"
	}
	if pending := run.PendingApproval(); pending.Revision != 0 {
		return "Approve " + string(pending.Kind)
	}
	return ""
}

func (run *Run) Submit(kind DocumentKind, body string, checks [][]string) error {
	if strings.TrimSpace(body) == "" {
		return errors.New("document is empty")
	}
	switch {
	case kind == Brief && run.Stage == Design:
	case kind == Plan && run.Stage == Planning && run.ApprovedBrief != 0:
		if len(checks) == 0 {
			return errors.New("implementation plan needs verification checks")
		}
		for _, command := range checks {
			if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
				return errors.New("verification command is empty")
			}
		}
	default:
		return ErrTransition
	}
	run.Documents = append(run.Documents, Document{
		Kind: kind, Revision: len(run.Documents) + 1, Body: body, Checks: checks,
	})
	run.Question = ""
	return nil
}

func (run *Run) Approve(kind DocumentKind, revision int) error {
	if revision <= 0 {
		return ErrApproval
	}
	if kind == Brief && run.ApprovedBrief == revision || kind == Plan && run.ApprovedPlan == revision {
		return nil
	}
	pending := run.PendingApproval()
	if pending.Revision != revision || pending.Kind != kind {
		return ErrApproval
	}
	switch kind {
	case Brief:
		run.ApprovedBrief = revision
		run.Stage = Planning
	case Plan:
		run.ApprovedPlan = revision
		run.RepairAttempts = 0
		run.Stage = Implement
	default:
		return ErrApproval
	}
	return nil
}

func (run *Run) Reopen(kind DocumentKind, reason string) error {
	if run.Stage == Complete || strings.TrimSpace(reason) == "" {
		return ErrTransition
	}
	switch kind {
	case Brief:
		if run.ApprovedBrief == 0 {
			return ErrTransition
		}
		run.ApprovedBrief = 0
		run.Stage = Design
	case Plan:
		if run.ApprovedPlan == 0 {
			return ErrTransition
		}
		run.Stage = Planning
	default:
		return ErrTransition
	}
	run.ApprovedPlan = 0
	run.Candidate = ""
	run.Review = Evidence{}
	run.Verification = Evidence{}
	run.Question = reason
	return nil
}

func (run *Run) SetCandidate(candidate string) error {
	if run.Stage != Implement || candidate == "" {
		return ErrTransition
	}
	run.Candidate = candidate
	run.Review = Evidence{}
	run.Verification = Evidence{}
	run.Stage = Review
	return nil
}

func (run *Run) RecordReview(candidate, details string, passed bool) error {
	if run.Stage != Review || run.Candidate != candidate || candidate == "" {
		return ErrTransition
	}
	run.Review = Evidence{Candidate: candidate, Details: details, Passed: passed}
	run.Stage = Implement
	if passed {
		run.Stage = Verify
	}
	return nil
}

func (run *Run) RecordVerification(candidate, details string, passed bool) error {
	if run.Stage != Verify || run.Candidate != candidate || candidate == "" {
		return ErrTransition
	}
	run.Verification = Evidence{Candidate: candidate, Details: details, Passed: passed}
	run.Stage = Implement
	if passed {
		run.Stage = Draft
	}
	return nil
}

func (run *Run) OpenedDraft(candidate, link string) error {
	if run.Stage != Draft || candidate == "" || run.Candidate != candidate ||
		run.Review.Candidate != candidate || !run.Review.Passed ||
		run.Verification.Candidate != candidate || !run.Verification.Passed {
		return fmt.Errorf("draft PR requires review and verification for the current candidate: %w", ErrTransition)
	}
	if !strings.HasPrefix(link, "https://") {
		return errors.New("draft PR has no HTTPS link")
	}
	run.PR = link
	run.Stage = Complete
	return nil
}

func (run *Run) stopAfterFailedRepairs(passed bool) error {
	if !passed && run.RepairAttempts >= 2 {
		run.Blocker = "Inspect the failed review or verification and retry"
	}
	return nil
}
