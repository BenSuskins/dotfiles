package pullrequests_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
)

const reviewURL = "https://github.com/team/service/pull/42"
const reviewHead = "0123456789abcdef0123456789abcdef01234567"

func fakeGitHub(t *testing.T, cases string) string {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\nbin=" + bin + "\ncase \"$*\" in\n" + cases + "\n*) echo \"unexpected: $*\" >&2; exit 2 ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	return bin
}

func TestReviewLoadsFilesCommentsAndProgress(t *testing.T) {
	fakeGitHub(t, `
*"/pulls/42/files"*) printf '%s' '[[{"filename":"go.sum","status":"modified","sha":"s1","patch":"@@ -1 +1 @@\n-a\n+b"},{"filename":"dir/a file.go","status":"modified","additions":1,"sha":"s2","patch":"@@ -1 +1,2 @@\n one\n+two"}]]' ;;
*"/pulls/42/comments"*) echo '[[{"path":"dir/a file.go","line":2,"side":"RIGHT","user":{"login":"ana"},"body":"Why **two**?"},{"path":"dir/a file.go","line":null,"body":"outdated"}]]' ;;
*"/contents/dir/a%20file.go?ref=`+reviewHead+`") printf 'one\ntwo\n' ;;
*"repos/team/service/pulls/42") echo '{"title":"Fix retry","head":{"sha":"`+reviewHead+`"}}' ;;`)
	saved := pullrequests.Progress{
		Viewed:   map[string]string{"go.sum": "s1"},
		Comments: []pullrequests.Comment{{Path: "dir/a file.go", Line: 1, Side: "RIGHT", Body: "Draft", Code: "one"}},
	}
	if err := pullrequests.SaveProgress(reviewURL, saved); err != nil {
		t.Fatal(err)
	}
	review, err := pullrequests.GitHub{}.Files(t.Context(), reviewURL)
	if err != nil {
		t.Fatal(err)
	}
	if review.Title != "Fix retry" || review.Head != reviewHead || review.Notice != "" {
		t.Errorf("unexpected review: %+v", review)
	}
	if len(review.Files) != 2 || review.Files[0].Path != "dir/a file.go" || !review.Files[1].Generated {
		t.Fatalf("generated files should come last: %+v", review.Files)
	}
	if comments := review.Files[0].Comments; len(comments) != 1 || comments[0].Body != "Why two?" || comments[0].Author != "ana" {
		t.Errorf("unexpected comments: %+v", comments)
	}
	if review.Progress.Viewed["go.sum"] != "s1" || len(review.Progress.Comments) != 1 || review.Progress.Comments[0].Line != 1 {
		t.Errorf("unexpected progress: %+v", review.Progress)
	}
	lines, err := pullrequests.GitHub{}.WholeFile(t.Context(), reviewURL, review.Head, "dir/a file.go")
	if err != nil || len(lines) != 2 {
		t.Errorf("WholeFile() = %+v, %v", lines, err)
	}
}

func TestSubmitPostsOnceAndKeepsCommentsOnFailure(t *testing.T) {
	bin := fakeGitHub(t, `
*"--method POST repos/team/service/pulls/42/reviews --input -")
  cat > "$bin/payload"
  if [ -e "$bin/fail" ]; then echo '{"message":"Unprocessable Entity","errors":["Can not approve your own pull request"]}'; echo "gh: HTTP 422" >&2; exit 1; fi
  echo '{}' ;;
*"/pulls/42/files"*|*"/pulls/42/comments"*) echo '[[]]' ;;
*"pulls/42") echo '{"head":{"sha":"`+reviewHead+`"}}' ;;`)
	comments := []pullrequests.Comment{
		{Path: "a.go", Line: 3, Side: "LEFT", Body: "Keep this", Code: "x"},
		{Path: "b.go", Body: "Lost line", Code: "y"},
	}
	progress := pullrequests.Progress{Viewed: map[string]string{"a.go": "s"}, Comments: comments}
	if err := pullrequests.SaveProgress(reviewURL, progress); err != nil {
		t.Fatal(err)
	}
	remaining := func() int {
		review, err := pullrequests.GitHub{}.Files(t.Context(), reviewURL)
		if err != nil {
			t.Fatal(err)
		}
		return len(review.Progress.Comments)
	}
	submission := pullrequests.Submission{Event: "APPROVE", Head: reviewHead, Body: " Nice ", Comments: comments}

	if err := os.WriteFile(filepath.Join(bin, "fail"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := pullrequests.GitHub{}.Submit(t.Context(), reviewURL, submission)
	if err == nil || !strings.Contains(err.Error(), "Can not approve your own pull request") || remaining() != 2 {
		t.Fatalf("a refused review should say why and keep its comments: %v", err)
	}
	os.Remove(filepath.Join(bin, "fail"))
	if err := (pullrequests.GitHub{}).Submit(t.Context(), reviewURL, submission); err != nil || remaining() != 0 {
		t.Fatalf("a sent review should clear its comments: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(bin, "payload"))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Commit   string `json:"commit_id"`
		Event    string
		Body     string
		Comments []map[string]any
	}
	if err := json.Unmarshal(content, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Commit != reviewHead || payload.Event != "APPROVE" || payload.Body != "Nice\n\n`b.go`: Lost line" ||
		len(payload.Comments) != 1 || payload.Comments[0]["side"] != "LEFT" || payload.Comments[0]["code"] != nil {
		t.Errorf("unexpected payload: %s", content)
	}
	for _, invalid := range []pullrequests.Submission{
		{Event: "MERGE", Head: reviewHead}, {Event: "APPROVE"},
		{Event: "COMMENT", Head: reviewHead}, {Event: "REQUEST_CHANGES", Head: reviewHead},
	} {
		if err := (pullrequests.GitHub{}).Submit(t.Context(), reviewURL, invalid); err == nil {
			t.Errorf("%+v should be refused", invalid)
		}
	}
}

func TestCheckoutFollowsHeadAndKeepsEdits(t *testing.T) {
	fakeGitHub(t, "")
	remote, cache := t.TempDir(), t.TempDir()
	run := func(arguments ...string) string {
		command := exec.Command("git", append([]string{"-C", remote, "-c", "user.name=t", "-c", "user.email=t@example.com"}, arguments...)...)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", arguments, output)
		}
		return strings.TrimSpace(string(output))
	}
	commit := func(content string) string {
		if err := os.WriteFile(filepath.Join(remote, "a.txt"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "--quiet", "-m", "change")
		run("update-ref", "refs/pull/42/head", "HEAD")
		return run("rev-parse", "HEAD")
	}
	run("init", "--quiet")
	first := commit("one")
	// Send the GitHub address to the local repository.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+remote+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/team/service.git")
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)

	directory, err := pullrequests.GitHub{}.Checkout(t.Context(), reviewURL, first)
	if err != nil {
		t.Fatal(err)
	}
	second := commit("two")
	if _, err := (pullrequests.GitHub{}).Checkout(t.Context(), reviewURL, second); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(directory, "a.txt")
	if content, _ := os.ReadFile(file); string(content) != "two" {
		t.Errorf("checkout has %q, want the new head", content)
	}
	if err := os.WriteFile(file, []byte("my edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (pullrequests.GitHub{}).Checkout(t.Context(), reviewURL, commit("three")); err == nil {
		t.Error("checkout should refuse to overwrite an edit")
	}
	if content, _ := os.ReadFile(file); string(content) != "my edit" {
		t.Errorf("the edit became %q", content)
	}
}
