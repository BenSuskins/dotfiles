package linear

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, status int, bodies ...string) (Client, *[]string) {
	t.Helper()
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "key" {
			t.Error("the API key is missing from the request")
		}
		body, _ := io.ReadAll(request.Body)
		requests = append(requests, string(body))
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, bodies[min(len(requests), len(bodies))-1])
	}))
	t.Cleanup(server.Close)
	return Client{Key: "key", Endpoint: server.URL}, &requests
}

func TestIssuesReadsEveryPage(t *testing.T) {
	client, requests := serve(t, http.StatusOK,
		`{"data":{"viewer":{"assignedIssues":{"pageInfo":{"hasNextPage":true,"endCursor":"next"},"nodes":[{"identifier":"ENG-1","dueDate":null,"cycle":null}]}}}}`,
		`{"data":{"viewer":{"assignedIssues":{"pageInfo":{"hasNextPage":false},"nodes":[{"identifier":"ENG-2","cycle":{"isFuture":true}}]}}}}`)
	issues, more, err := client.Issues(t.Context(), time.Date(2026, 12, 31, 9, 0, 0, 0, time.Local))
	if err != nil || more || len(issues) != 2 || !issues[1].Cycle.IsFuture {
		t.Fatalf("Issues() = %+v, %v, %v", issues, more, err)
	}
	var second struct{ Variables map[string]any }
	if err := json.Unmarshal([]byte((*requests)[1]), &second); err != nil {
		t.Fatal(err)
	}
	if second.Variables["after"] != "next" || second.Variables["today"] != "2026-12-31" {
		t.Errorf("second page variables = %v", second.Variables)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		status     int
		body, want string
	}{
		{401, `{"errors":[{"message":"no","extensions":{"code":"AUTHENTICATION_ERROR"}}]}`, "rejected the API key"},
		{429, `{"errors":[{"message":"slow","extensions":{"code":"RATELIMITED"}}]}`, "rate limit"},
		{200, `{"data":null,"errors":[{"message":"Entity not found"}]}`, "Entity not found"},
		{502, `<html>`, "502"},
		{200, `<html>`, "decode"},
	}
	for _, test := range tests {
		client, _ := serve(t, test.status, test.body)
		_, _, err := client.Issues(t.Context(), time.Now())
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%d %s: error = %v, want %q", test.status, test.body, err, test.want)
		}
	}
}

func TestIdentifierOf(t *testing.T) {
	for link, want := range map[string]string{
		"https://linear.app/acme/issue/ENG-12/fix-retry": "ENG-12",
		"https://linear.app/acme/issue/ENG-12":           "ENG-12",
		"https://linear.app/acme/project/x":              "",
		"https://github.com/team/service/pull/42":        "",
		"http://linear.app/acme/issue/ENG-12":            "",
	} {
		if got, _ := IdentifierOf(link); got != want {
			t.Errorf("IdentifierOf(%q) = %q, want %q", link, got, want)
		}
	}
}
