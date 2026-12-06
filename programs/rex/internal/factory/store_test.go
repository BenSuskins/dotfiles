package factory

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestStoreReopensPendingDecisionAndSerializesApprovals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "factory.sqlite")
	store, err := OpenStore(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Create(t.Context(), Run{ID: "run", Stage: Design})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(t.Context(), run.ID, func(run *Run) error {
		return run.Submit(Brief, "Ready for approval", nil)
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = OpenStore(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	run, err = store.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Attention() != "Approve product brief" {
		t.Fatalf("restored attention is %q", run.Attention())
	}
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := store.Update(t.Context(), run.ID, func(current *Run) error {
				return current.Approve(Brief, run.PendingApproval().Revision)
			})
			results <- err
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Update(t.Context(), run.ID, func(current *Run) error {
		return current.Approve(Plan, 1)
	}); !errors.Is(err, ErrApproval) {
		t.Fatalf("bad approval error = %v", err)
	}
	run, err = store.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Stage != Planning || run.ApprovedBrief != 1 || run.ApprovedPlan != 0 {
		t.Fatalf("unexpected persisted approval: %+v", run)
	}
}
