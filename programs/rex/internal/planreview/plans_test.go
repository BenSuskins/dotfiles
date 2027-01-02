package planreview

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

const session = "5e5c2715-4f42-49bc-a987-669958faff26"

const sample = `# Faster search

Search the **open file** first,
then the rest.

- Keep the ` + "`index`" + ` warm
  - Reuse it
- [x] Match headings

1. First
2. Second

> A quiet note

` + "```go\nfunc main() {\n\n}\n```" + `

| Stage | Target |
| --- | ---: |
| Open | 4 ms |

---

Done &amp; dusted
`

func TestParse(t *testing.T) {
	var got []string
	for _, element := range parse(sample) {
		got = append(got, fmt.Sprintf("%d-%d %s %d%s %s", element.Line, element.End, element.Kind, element.Indent, element.Marker, element.plain()))
	}
	want := []string{
		"1-1 heading 0 Faster search",
		"3-4 text 0 Search the open file first, then the rest.",
		"6-6 text 1• Keep the index warm",
		"7-7 text 2• Reuse it",
		"8-8 text 1[x] Match headings",
		"10-10 text 11. First",
		"11-11 text 12. Second",
		"13-13 text 0 A quiet note",
		"16-16 code 0 func main() {",
		"17-17 code 0 ",
		"18-18 code 0 }",
		"21-21 row 0 Stage | Target",
		"23-23 row 0 Open | 4 ms",
		"24-24 rule 0 ",
		"27-27 text 0 Done & dusted",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestParseOddMarkdown(t *testing.T) {
	for _, source := range []string{"", "\n\n", "-", "- \n- a", "```", "```\n```", "| a |\n|---|", "> ", "#", "1.\n\n   b", "<div>\nx\n</div>", "- ```\n  x\n  ```"} {
		for _, element := range parse(source) {
			if element.Line < 1 || element.End < element.Line {
				t.Errorf("%q gave lines %d to %d", source, element.Line, element.End)
			}
		}
	}
}

// run calls a block's request and returns the plan that it prints.
func run(t *testing.T, request Request) (planJSON, error) {
	t.Helper()
	request.Session = session
	var output bytes.Buffer
	err := WriteJSON(context.Background(), &output, request)
	var plan planJSON
	if err == nil {
		err = json.Unmarshal(output.Bytes(), &plan)
	}
	return plan, err
}

func must(t *testing.T, request Request) planJSON {
	t.Helper()
	plan, err := run(t, request)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// present runs the hook until the plan waits. The channel gets its output.
func present(t *testing.T, ctx context.Context, text string, version int) <-chan string {
	t.Helper()
	input, _ := json.Marshal(map[string]any{
		"hook_event_name": "PermissionRequest", "session_id": session, "cwd": "/work/shop/.claude/worktrees/search",
		"tool_input": map[string]string{"plan": text, "planFilePath": "/plan.md"},
	})
	result := make(chan string, 1)
	go func() {
		var output bytes.Buffer
		if err := Hook(ctx, bytes.NewReader(input), &output, ""); err != nil {
			t.Error(err)
		}
		result <- output.String()
	}()
	for range 100 {
		if plan, err := run(t, Request{Kind: "show"}); err == nil && plan.Version == version {
			return result
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the plan did not arrive")
	return nil
}

func TestReviewLoop(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	first := present(t, t.Context(), "# Plan\n\nKeep this\n\nChange this\n", 1)
	if plan, found := Waiting(session[:8]); !found || plan.title() != "Plan" {
		t.Fatalf("the thread's ID found %v %q", found, plan.title())
	}
	must(t, Request{Kind: "add", Version: 1, Line: 3, Text: "Good"})
	plan := must(t, Request{Kind: "add", Version: 1, Line: 5, Text: "To what?"})
	if plan.Name != "shop" || plan.Unsent != 2 {
		t.Errorf("got folder %q and %d unsent", plan.Name, plan.Unsent)
	}
	must(t, Request{Kind: "resolve", ID: 1})
	if _, err := run(t, Request{Kind: "approve", Version: 1}); err == nil {
		t.Error("approved a plan with a comment that was not sent")
	}
	plan = must(t, Request{Kind: "send", Version: 1, Text: "Nearly there"})
	if plan.State != revising || plan.Comments[0].State != resolved || plan.Comments[1].State != sent {
		t.Errorf("after sending, got %s with %+v", plan.State, plan.Comments)
	}
	output := <-first
	for _, part := range []string{`"behavior":"deny"`, "Nearly there", "Line 5", "Change this", "To what?"} {
		if !strings.Contains(output, part) {
			t.Errorf("Claude did not get %q in %s", part, output)
		}
	}
	if strings.Contains(output, "Good") {
		t.Error("Claude got a resolved comment")
	}
	if _, err := run(t, Request{Kind: "send", Version: 1, Text: "More"}); err == nil {
		t.Error("sent to a session that does not wait")
	}

	second := present(t, t.Context(), "# Plan\n\nNew line\n\nKeep this\n\nChanged\n", 2)
	plan = must(t, Request{Kind: "show"})
	if plan.Comments[0].Line != 5 || plan.Comments[1].Line != 0 {
		t.Errorf("the comments moved to lines %d and %d", plan.Comments[0].Line, plan.Comments[1].Line)
	}
	var marked []int
	for _, element := range plan.Elements {
		if element.Changed {
			marked = append(marked, element.Line)
		}
	}
	if !slices.Equal(marked, []int{3, 7}) {
		t.Errorf("marked lines %v as changed", marked)
	}
	// The person began to write before the new version came.
	plan = must(t, Request{Kind: "add", Version: 1, Line: 3, Text: "Late"})
	if late := plan.Comments[2]; late.Line != 5 {
		t.Errorf("the late comment is on line %d", late.Line)
	}
	must(t, Request{Kind: "delete", ID: 3})
	if plan = must(t, Request{Kind: "approve", Version: 2}); plan.State != approved {
		t.Errorf("after the approval, got %s", plan.State)
	}
	if output := <-second; !strings.Contains(output, `"behavior":"allow"`) || !strings.Contains(output, "planFilePath") {
		t.Errorf("the approval was %s", output)
	}
}

func TestAnswerInTheTerminal(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	done := present(t, ctx, "# Plan\n", 1)
	cancel() // Claude Code ends the hook.
	if output := <-done; output != "" {
		t.Errorf("the hook answered %s", output)
	}
	if plan := must(t, Request{Kind: "show"}); plan.State != closed {
		t.Errorf("got %s, want closed", plan.State)
	}

	done = present(t, t.Context(), "# Plan\n", 2)
	accepted := strings.NewReader(`{"hook_event_name":"PostToolUse","session_id":"` + session + `"}`)
	if err := Hook(t.Context(), accepted, &bytes.Buffer{}, ""); err != nil {
		t.Fatal(err)
	}
	if output := <-done; output != "" {
		t.Errorf("the hook answered %s", output)
	}
	if plan := must(t, Request{Kind: "show"}); plan.State != approved {
		t.Errorf("got %s, want approved", plan.State)
	}
}

func TestReplyWithoutAPlan(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	stop := func() {
		t.Helper()
		ended := strings.NewReader(`{"hook_event_name":"Stop","session_id":"` + session + `"}`)
		if err := Hook(t.Context(), ended, &bytes.Buffer{}, ""); err != nil {
			t.Fatal(err)
		}
	}
	stop() // Most sessions never make a plan.
	done := present(t, t.Context(), "# Plan\n", 1)
	must(t, Request{Kind: "send", Version: 1, Text: "Why?"})
	<-done
	stop()
	if plan := must(t, Request{Kind: "show"}); plan.State != replied {
		t.Errorf("got %s, want replied", plan.State)
	}
}

func TestSessionsStayInTheirFolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	store, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.update("../escape", func(*Plan) error { return nil }); err == nil {
		t.Error("wrote outside the folder")
	}
}
