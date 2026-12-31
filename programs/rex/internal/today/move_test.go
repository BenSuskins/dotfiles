package today

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/linear"
)

const link = "https://linear.app/acme/issue/ENG-1/x"

// fakeLinear has an issue in "Doing" and records the changes.
func fakeLinear(t *testing.T, update string) (linear.Client, *[]string) {
	t.Helper()
	var updates []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		if strings.Contains(string(body), "issueUpdate") {
			updates = append(updates, string(body))
			_, _ = io.WriteString(writer, update)
			return
		}
		_, _ = io.WriteString(writer, `{"data":{"issue":{"state":{"id":"doing"},"team":{"states":{"nodes":[
			{"id":"done","name":"Done","type":"completed","position":1},
			{"id":"review","name":"In Review","type":"started","position":9},
			{"id":"doing","name":"Doing","type":"started","position":2},
			{"id":"gone","name":"Canceled","type":"canceled","position":3},
			{"id":"same","name":"Duplicate","type":"duplicate","position":4},
			{"id":"later","name":"Backlog","type":"backlog","position":0},
			{"id":"todo","name":"Todo","type":"unstarted","position":1}]}}}}}`)
	}))
	t.Cleanup(server.Close)
	return linear.Client{Key: "key", Endpoint: server.URL}, &updates
}

func TestStates(t *testing.T) {
	client, _ := fakeLinear(t, "")
	columns, err := states(t.Context(), client, link)
	var names []string
	for _, column := range columns {
		names = append(names, column.Name)
	}
	if want := "Backlog,Todo,Doing,In Review,Done,Canceled"; err != nil || strings.Join(names, ",") != want {
		t.Fatalf("states() = %v, %v, want %s", names, err, want)
	}
	if !columns[2].Current || columns[0].OnBoard || !columns[4].OnBoard {
		t.Errorf("columns = %+v", columns)
	}
}

func TestMove(t *testing.T) {
	moved := `{"data":{"issueUpdate":{"success":true,"issue":{"state":{"id":"x","name":"X","type":"started"}}}}}`
	for _, test := range []struct {
		state string
		step  int
		want  string // The state sent to Linear, or empty for an error.
	}{
		{"", 1, "review"}, {"", -1, "todo"}, {"", -2, ""}, {"", 3, ""}, {"gone", 0, "gone"},
	} {
		client, updates := fakeLinear(t, moved)
		_, err := move(t.Context(), client, link, test.state, test.step)
		if test.want == "" {
			if err == nil || len(*updates) > 0 {
				t.Errorf("step %d should change nothing, got %v, %v", test.step, *updates, err)
			}
		} else if err != nil || len(*updates) != 1 || !strings.Contains((*updates)[0], `"state":"`+test.want+`"`) || !strings.Contains((*updates)[0], `"id":"ENG-1"`) {
			t.Errorf("state %q, step %d sent %v, %v, want %s", test.state, test.step, *updates, err, test.want)
		}
	}
}

func TestMoveWithReadOnlyKey(t *testing.T) {
	client, _ := fakeLinear(t, `{"errors":[{"message":"No","extensions":{"type":"forbidden"}}]}`)
	if _, err := move(t.Context(), client, link, "todo", 0); err == nil || !strings.Contains(err.Error(), "needs write access") {
		t.Errorf("error = %v", err)
	}
	client, _ = fakeLinear(t, `{"data":{"issueUpdate":{"success":false}}}`)
	if _, err := move(t.Context(), client, link, "todo", 0); err == nil {
		t.Error("a refused change should fail")
	}
}
