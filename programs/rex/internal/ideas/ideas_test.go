package ideas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// repository returns a Git repository with one commit, and its empty list.
func repository(t *testing.T) store {
	t.Helper()
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(name, "test")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run(t, folder, "git", "init", "--quiet", "--initial-branch=main")
	write(t, filepath.Join(folder, "file"), "one\ntwo\n")
	run(t, folder, "git", "add", ".")
	run(t, folder, "git", "commit", "--quiet", "-m", "first")
	store, err := openStore(folder)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func run(t *testing.T, folder, name string, arguments ...string) {
	t.Helper()
	command := exec.Command(name, arguments...)
	command.Dir = folder
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, arguments, err, output)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func must(t *testing.T) func(List, error) List {
	return func(list List, err error) List {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
}

func texts(list List) string {
	var names []string
	for _, idea := range list.Ideas {
		names = append(names, idea.Text)
	}
	return strings.Join(names, " ")
}

func TestEditingTheList(t *testing.T) {
	store, must := repository(t), must(t)
	must(store.add("  a\n"))
	must(store.add("b"))
	list := must(store.add("c"))
	id := list.Ideas[0].ID
	if _, err := store.add(" \n"); err == nil {
		t.Error("an empty idea should fail")
	}
	for _, step := range []struct {
		name string
		list List
		want string
	}{
		{"move down", must(store.move(id, 1)), "b a c"},
		{"move past the end", must(store.move(id, 9)), "b c a"},
		{"move up", must(store.move(id, -1)), "b a c"},
		{"edit", must(store.edit(id, "A")), "b A c"},
		{"delete", must(store.remove(id)), "b c"},
		{"restore", must(store.restore()), "b A c"},
	} {
		if got := texts(step.list); got != step.want {
			t.Errorf("%s: %q, want %q", step.name, got, step.want)
		}
	}
	if _, err := store.restore(); err == nil {
		t.Error("a second restore should fail")
	}
}

func TestWorktreesShareTheList(t *testing.T) {
	store := repository(t)
	linked := filepath.Join(t.TempDir(), "linked")
	run(t, store.folder, "git", "worktree", "add", "--quiet", linked)
	other, err := openStore(linked)
	if err != nil || other != store {
		t.Errorf("openStore(worktree) = %+v, %v, want %+v", other, err, store)
	}
}

// fake is a Claude Code program that lists the threads in a file, and adds one
// for each start.
func fake(t *testing.T) (program string, threads func(lines ...string)) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "threads")
	program = filepath.Join(t.TempDir(), "claude")
	write(t, program, `#!/bin/sh
if [ "$1" = agents ]; then cat '`+path+`'; exit; fi
case "$3" in *broken*) echo 'Workspace not trusted' >&2; exit 1;; esac
printf '%s' "$4" > "$0.brief"
echo "backgrounded · s1 · $3"`)
	return program, func(lines ...string) {
		t.Helper()
		write(t, path, "["+strings.Join(lines, ",")+"]")
	}
}

func thread(id, name, state, folder string) string {
	return fmt.Sprintf(`{"id": %q, "kind": "background", "name": %q, "state": %q, "cwd": %q, "startedAt": %d}`,
		id, name, state, folder, time.Now().UnixMilli())
}

func TestTheCoordinatorsThreadsBelongToTheIdea(t *testing.T) {
	store, must := repository(t), must(t)
	program, threads := fake(t)
	id := must(store.add("Stack shots")).Ideas[0].ID
	must(store.add("other"))
	if id != "IDEA-1" {
		t.Fatalf("the first idea is %s", id)
	}
	must(store.planned([]string{id}))
	worktree := filepath.Join(store.folder, ".claude/worktrees/stacks")
	run(t, store.folder, "git", "worktree", "add", "--quiet", "-b", "stacks", worktree)

	refreshed := func() Idea { return must(refresh(t.Context(), store, program)).Ideas[0] }
	threads(
		thread("x1", "IDEA-12 something else", "working", store.folder),
		thread("x2", "IDEA-1 in another repository", "working", "/elsewhere"),
	)
	if got := refreshed(); got.State != planning || len(got.Threads) != 0 {
		t.Errorf("before the coordinator starts a thread: %+v", got)
	}
	threads(
		thread("a1", "IDEA-1 Group shots", "blocked", worktree),
		thread("a2", "IDEA-1 Show stacks", "working", store.folder),
	)
	if got := refreshed(); got.State != waiting || len(got.Threads) != 2 {
		t.Errorf("one thread waits: %+v", got)
	}

	// One committed change, one that is not, and a new file.
	write(t, filepath.Join(worktree, "file"), "one\n2\n")
	run(t, worktree, "git", "commit", "--quiet", "-am", "change")
	write(t, filepath.Join(worktree, "file"), "one\n2\n3\n")
	write(t, filepath.Join(worktree, "new"), "a\nb")
	threads(
		thread("a1", "IDEA-1 Group shots", "done", worktree),
		thread("a2", "IDEA-1 Show stacks", "stopped", store.folder),
	)
	if got := refreshed(); got.State != done || got.Added != 4 || got.Removed != 1 {
		t.Errorf("the work is done: %+v", got)
	}

	// Merged work keeps its numbers, and so does a thread that was removed.
	run(t, worktree, "git", "add", ".")
	run(t, worktree, "git", "commit", "--quiet", "-m", "rest")
	run(t, store.folder, "git", "merge", "--quiet", "stacks")
	if got := refreshed(); got.Added != 4 || got.Removed != 1 {
		t.Errorf("after the merge: %+v", got)
	}
	old := thread("a1", "IDEA-1 Group shots", "done", worktree)
	threads()
	if got := refreshed(); got.State != done || got.Added != 4 {
		t.Errorf("after its threads were removed: %+v", got)
	}

	time.Sleep(2 * time.Millisecond)
	must(store.tick(id, true))
	threads(old)
	if got := refreshed(); got.State != "" || !got.Ticked {
		t.Errorf("a new try found the old thread: %+v", got)
	}
}

func TestSendingToClaude(t *testing.T) {
	store, must := repository(t), must(t)
	program, threads := fake(t)
	id := must(store.add("Open raw files")).Ideas[0].ID
	must(store.scope(id, "Only two cameras"))
	broken := must(store.add("broken")).Ideas[1].ID

	if _, err := send(t.Context(), store, program, nil); err == nil {
		t.Error("sending nothing should fail")
	}
	_, err := send(t.Context(), store, program, []string{id, broken})
	if err == nil || err.Error() != "Workspace not trusted" {
		t.Errorf("error = %v", err)
	}
	list := must(store.read())
	if got := list.Ideas[0]; got.State != working || got.Ticked || len(got.Threads) != 1 || got.Threads[0].ID != "s1" {
		t.Errorf("sent idea = %+v", got)
	}
	if got := list.Ideas[1]; got.State != "" || !got.Ticked {
		t.Errorf("idea that failed to start = %+v", got)
	}
	if got, _ := os.ReadFile(program + ".brief"); !strings.Contains(string(got), "Only two cameras") {
		t.Errorf("the brief leaves out the scope: %s", got)
	}
	if _, err := store.tick(id, true); err == nil {
		t.Error("an idea that is being built cannot be ticked")
	}
	if _, err := store.choose([]string{id}); err == nil {
		t.Error("an idea that is being built cannot be sent again")
	}

	threads()
	if got := must(refresh(t.Context(), store, program)).Ideas[0]; got.State != working {
		t.Errorf("a session that is not listed yet: %+v", got)
	}
	// Claude Code may give the session another name.
	threads(thread("s1", "Camera support", "blocked", store.folder))
	if got := must(refresh(t.Context(), store, program)).Ideas[0]; got.State != waiting {
		t.Errorf("the session under another name: %+v", got)
	}
	must(store.update(func(list *List) error {
		list.Ideas[0].Since = time.Now().Add(-time.Hour)
		return nil
	}))
	threads()
	if got := must(refresh(t.Context(), store, program)).Ideas[0]; got.State != stopped {
		t.Errorf("a session that was removed: %+v", got)
	}
}

func TestTheHandoffSavesTheScope(t *testing.T) {
	store, must := repository(t), must(t)
	must(store.add("stacks"))
	must(store.scope("IDEA-1", "Earlier scope"))
	// A shell stands in for the coordinator, and runs the command that it gets.
	self := filepath.Join(t.TempDir(), "it's rex ideas")
	write(t, self, `#!/bin/sh
printf '%s|' "$@"; cat`)
	var output bytes.Buffer
	if err := WriteJSON(t.Context(), nil, &output, Request{Kind: "handoff", Folder: store.folder, ID: "IDEA-1", Self: self}); err != nil {
		t.Fatal(err)
	}
	var got struct{ Brief string }
	if err := json.Unmarshal(output.Bytes(), &got); err != nil || !strings.Contains(got.Brief, "Earlier scope") {
		t.Fatalf("handoff = %q, %v", got.Brief, err)
	}
	from, to := strings.Index(got.Brief, quote(self)), strings.LastIndex(got.Brief, "\nSCOPE\n")
	printed, err := exec.Command("sh", "-c", got.Brief[from:to]+"\nSCOPE\n").Output()
	if want := "--json=scope|--folder=" + store.folder + "|--id=IDEA-1|THE SCOPE OF"; err != nil || !strings.HasPrefix(string(printed), want) {
		t.Errorf("the save command gives %q, %v, want %q", printed, err, want)
	}

	output.Reset()
	request := Request{Kind: "scope", Folder: store.folder, ID: "IDEA-1"}
	if err := WriteJSON(t.Context(), strings.NewReader(" \n"), &output, request); err == nil {
		t.Error("an empty scope should fail")
	}
	if err := WriteJSON(t.Context(), strings.NewReader("New scope\n"), &output, request); err != nil {
		t.Fatal(err)
	}
	if list := must(store.read()); list.Ideas[0].Scope != "New scope" {
		t.Errorf("idea = %+v", list.Ideas[0])
	}
}

func TestChangesLeavesOutTheDefaultBranch(t *testing.T) {
	store := repository(t)
	origin, worktree := t.TempDir(), filepath.Join(t.TempDir(), "work")
	run(t, origin, "git", "clone", "--quiet", "--bare", store.folder, ".")
	run(t, store.folder, "git", "remote", "add", "origin", origin)
	run(t, store.folder, "git", "fetch", "--quiet")
	run(t, store.folder, "git", "remote", "set-head", "origin", "main")
	run(t, store.folder, "git", "worktree", "add", "--quiet", "-b", "work", worktree)
	write(t, filepath.Join(store.folder, "theirs"), "1\n2\n3\n")
	run(t, store.folder, "git", "add", "theirs")
	run(t, store.folder, "git", "commit", "--quiet", "-m", "theirs")
	run(t, store.folder, "git", "push", "--quiet", "origin", "main")
	run(t, worktree, "git", "merge", "--quiet", "origin/main")
	write(t, filepath.Join(worktree, "mine"), "1\n")
	if added, removed, err := changes(t.Context(), store.folder, worktree); err != nil || added != 1 || removed != 0 {
		t.Errorf("changes() = %d, %d, %v, want 1, 0", added, removed, err)
	}
}

func TestWriteJSONKeepsTheIdeasWhenClaudeFails(t *testing.T) {
	store, must := repository(t), must(t)
	must(store.add("idea"))
	must(store.planned([]string{"IDEA-1"}))
	var output bytes.Buffer
	if err := WriteJSON(t.Context(), nil, &output, Request{Kind: "list", Folder: store.folder, Claude: "/nowhere/claude"}); err != nil {
		t.Fatal(err)
	}
	var got ideasJSON
	if err := json.Unmarshal(output.Bytes(), &got); err != nil || len(got.Ideas) != 1 || got.Notice == "" {
		t.Errorf("list = %+v, %v", got, err)
	}
}
