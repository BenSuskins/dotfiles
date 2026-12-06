package factory

import (
	"errors"
	"testing"
)

func TestApprovalsRequireTheCurrentRevisionInOrder(t *testing.T) {
	run := Run{Stage: Design}

	if err := run.Approve(Plan, 1); !errors.Is(err, ErrApproval) {
		t.Fatalf("approved a plan before the brief: %v", err)
	}

	if err := run.Submit(Brief, "First brief", nil); err != nil {
		t.Fatal(err)
	}
	first := run.Current(Brief).Revision
	if err := run.Submit(Brief, "Revised brief", nil); err != nil {
		t.Fatal(err)
	}
	if err := run.Approve(Brief, first); !errors.Is(err, ErrApproval) {
		t.Fatalf("approved a stale brief: %v", err)
	}
	if err := run.Approve(Brief, run.Current(Brief).Revision); err != nil {
		t.Fatal(err)
	}
	if run.Stage != Planning {
		t.Fatalf("stage is %s, want %s", run.Stage, Planning)
	}

	checks := [][]string{{"go", "test", "./..."}}
	if err := run.Submit(Plan, "Implement the approved scope", checks); err != nil {
		t.Fatal(err)
	}
	revision := run.Current(Plan).Revision
	for attempt := 0; attempt < 2; attempt++ {
		if err := run.Approve(Plan, revision); err != nil {
			t.Fatal(err)
		}
	}
	if run.Stage != Implement {
		t.Fatalf("stage is %s, want %s", run.Stage, Implement)
	}

	if err := run.Reopen(Brief, "Scope changed"); err != nil {
		t.Fatal(err)
	}
	if err := run.Approve(Plan, revision); !errors.Is(err, ErrApproval) {
		t.Fatalf("approved a plan after reopening the brief: %v", err)
	}
}

func TestDraftRequiresEvidenceForTheSameCandidate(t *testing.T) {
	run := Run{Stage: Implement}
	if err := run.SetCandidate("first"); err != nil {
		t.Fatal(err)
	}
	if err := run.RecordReview("first", "Matches the scope", true); err != nil {
		t.Fatal(err)
	}
	if err := run.RecordVerification("first", "Fail", false); err != nil {
		t.Fatal(err)
	}
	if err := run.SetCandidate("second"); err != nil {
		t.Fatal(err)
	}

	if err := run.RecordReview("first", "Old review", true); !errors.Is(err, ErrTransition) {
		t.Fatalf("accepted review for a different candidate: %v", err)
	}
	if err := run.OpenedDraft("second", "https://github.com/example/repo/pull/1"); !errors.Is(err, ErrTransition) {
		t.Fatalf("opened draft without checks: %v", err)
	}
	if err := run.RecordReview("second", "Matches the scope", true); err != nil {
		t.Fatal(err)
	}
	if err := run.RecordVerification("second", "Pass", true); err != nil {
		t.Fatal(err)
	}
	if err := run.OpenedDraft("second", "https://github.com/example/repo/pull/1"); err != nil {
		t.Fatal(err)
	}
	if run.Stage != Complete || run.Attention() != "" {
		t.Fatalf("completed run still needs attention: %+v", run)
	}
}
