package factory

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentReportsCannotApproveOrDiscloseTheReportToken(t *testing.T) {
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "factory.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	_, err = store.Create(t.Context(), Run{ID: "run", Stage: Design, ReportToken: "private-token"})
	if err != nil {
		t.Fatal(err)
	}
	handler := (&coordinator{store: store}).handler()
	for _, attempt := range []struct {
		method, path, body, token string
		status                    int
	}{
		{http.MethodPost, "/runs/run/report", `{"kind":"brief","body":"Ready"}`, "wrong-token", 400},
		{http.MethodPost, "/runs/run/report", `{"kind":"brief","body":"Ready"}`, "private-token", 200},
		{http.MethodPost, "/runs/run/report", `{"kind":"approve","body":"Approved"}`, "private-token", 400},
		{http.MethodGet, "/runs/run", "", "", 200},
		{http.MethodGet, "/runs", "", "", 200},
	} {
		request := httptest.NewRequest(attempt.method, attempt.path, strings.NewReader(attempt.body))
		request.Header.Set("Factory-Report-Token", attempt.token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != attempt.status || strings.Contains(response.Body.String(), "private-token") {
			t.Fatalf("%s %s returned %d", attempt.method, attempt.path, response.Code)
		}
	}
	run, err := store.Get(t.Context(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if run.Stage != Design || run.PendingApproval().Revision != 1 || run.ApprovedBrief != 0 {
		t.Fatal("agent report advanced past approval")
	}
}
