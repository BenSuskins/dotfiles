package ideas

import (
	"bytes"
	"encoding/json"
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

func TestClaudeFromSendToDone(t *testing.T) {
	store, must := repository(t), must(t)
	threads := filepath.Join(t.TempDir(), "threads")
	program := filepath.Join(t.TempDir(), "claude")
	write(t, program, `#!/bin/sh
if [ "$1" = agents ]; then cat '`+threads+`'; exit; fi
case "$3" in *broken*) echo 'Workspace not trusted' >&2; exit 1;; esac
echo "backgrounded · s1 · $3"`)
	agents := Agents{Claude: program}

	if _, err := agents.send(t.Context(), store, "claude"); err == nil {
		t.Error("sending nothing should fail")
	}
	if _, err := agents.send(t.Context(), store, "codex"); err == nil {
		t.Error("Codex is not set up, so it should fail")
	}
	id := must(store.add("Open Canon CR3 files")).Ideas[0].ID
	must(store.add("not ticked"))
	must(store.tick(id, true))
	idea := must(agents.send(t.Context(), store, "claude")).Ideas[0]
	if idea.State != working || idea.Session != "s1" || idea.Ticked {
		t.Fatalf("sent idea = %+v", idea)
	}
	if want := filepath.Join(store.folder, ".claude/worktrees/idea-open-canon-cr3-files-"+id); idea.Folder != want {
		t.Errorf("worktree = %s, want %s", idea.Folder, want)
	}
	if status, _ := git(t.Context(), store.folder, "status", "--porcelain"); status != "" {
		t.Errorf("the worktree shows in git status: %s", status)
	}
	if _, err := store.tick(id, true); err == nil {
		t.Error("an idea that is being worked on cannot be sent again")
	}

	state := func(name string) Idea {
		write(t, threads, `[{"id": "s1", "kind": "background", "state": "`+name+`"}]`)
		return must(agents.refresh(t.Context(), store)).Ideas[0]
	}
	if got := state("blocked"); got.State != waiting {
		t.Errorf("blocked session: %+v", got)
	}
	// One committed change, one that is not, and a new file.
	write(t, filepath.Join(idea.Folder, "file"), "one\n2\n")
	run(t, idea.Folder, "git", "commit", "--quiet", "-am", "change")
	write(t, filepath.Join(idea.Folder, "file"), "one\n2\n3\n")
	write(t, filepath.Join(idea.Folder, "new"), "a\nb")
	if got := state("done"); got.State != done || got.Added != 4 || got.Removed != 1 {
		t.Errorf("finished session: %+v", got)
	}

	must(store.tick(id, true))
	if again := must(agents.send(t.Context(), store, "claude")).Ideas[0]; again.Folder != idea.Folder || again.Base != idea.Base {
		t.Errorf("the second try left the first worktree: %+v", again)
	}

	broken := must(store.add("broken")).Ideas[2].ID
	must(store.tick(broken, true))
	for range 2 { // The second try finds the worktree of the first.
		if _, err := agents.send(t.Context(), store, "claude"); err == nil || err.Error() != "Workspace not trusted" {
			t.Errorf("error = %v", err)
		}
		if list, _ := store.read(); !list.Ideas[2].Ticked || list.Ideas[2].State != "" {
			t.Errorf("idea that failed to start = %+v", list.Ideas[2])
		}
	}
}

func TestChangesLeavesOutTheDefaultBranch(t *testing.T) {
	store, must := repository(t), must(t)
	origin := t.TempDir()
	run(t, origin, "git", "clone", "--quiet", "--bare", store.folder, ".")
	run(t, store.folder, "git", "remote", "add", "origin", origin)
	run(t, store.folder, "git", "fetch", "--quiet")
	run(t, store.folder, "git", "remote", "set-head", "origin", "main")
	idea := must(store.add("merge")).Ideas[0]
	base, err := startingPoint(t.Context(), store.folder)
	if err != nil {
		t.Fatal(err)
	}
	if idea.Folder, idea.Base, err = addWorktree(t.Context(), store.folder, base, idea); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(store.folder, "theirs"), "1\n2\n3\n")
	run(t, store.folder, "git", "add", "theirs")
	run(t, store.folder, "git", "commit", "--quiet", "-m", "theirs")
	run(t, store.folder, "git", "push", "--quiet", "origin", "main")
	run(t, idea.Folder, "git", "merge", "--quiet", "origin/main")
	write(t, filepath.Join(idea.Folder, "mine"), "1\n")
	if added, removed, err := changes(t.Context(), idea); err != nil || added != 1 || removed != 0 {
		t.Errorf("changes() = %d, %d, %v, want 1, 0", added, removed, err)
	}
}

func TestCodexTurns(t *testing.T) {
	store, must := repository(t), must(t)
	agents := Agents{Codex: "/bin/codex"}
	id := must(store.add("idea")).Ideas[0].ID
	must(store.tick(id, true))
	idea := must(agents.send(t.Context(), store, "codex")).Ideas[0]
	if idea.State != starting || idea.Folder == "" {
		t.Fatalf("sent idea = %+v", idea)
	}
	command, err := codexCommand("codex", "/bin/rex-ideas", store.folder, idea)
	if err != nil || len(command) != 4 || !strings.HasPrefix(command[2], `notify=["/bin/rex-ideas","--json=finished"`) {
		t.Errorf("codexCommand() = %q, %v", command, err)
	}

	turn := func() Idea {
		t.Helper()
		if err := finished(t.Context(), store, id, `{"type": "agent-turn-complete", "thread-id": "t1"}`); err != nil {
			t.Fatal(err)
		}
		return must(store.read()).Ideas[0]
	}
	if got := turn(); got.State != waiting || got.Session != "t1" {
		t.Errorf("a turn without changes: %+v", got)
	}
	command, _ = codexCommand("codex", "self", store.folder, turn())
	if got := strings.Join(command[3:], " "); got != "resume t1" {
		t.Errorf("codexCommand() continues with %q", got)
	}
	// The tab was closed, so its process is gone.
	if got := must(agents.refresh(t.Context(), store)).Ideas[0]; got.State != stopped {
		t.Errorf("without a process: %+v", got)
	}
	write(t, filepath.Join(idea.Folder, "file"), "one\n")
	if got := turn(); got.State != done || got.Removed != 1 {
		t.Errorf("a turn with changes: %+v", got)
	}
}

func TestAStartThatNeverHappensFails(t *testing.T) {
	store, must := repository(t), must(t)
	must(store.add("idea"))
	must(store.update(func(list *List) error {
		list.Ideas[0].State, list.Ideas[0].SentAt = starting, time.Now().Add(-startLimit)
		return nil
	}))
	if got := must(Agents{}.refresh(t.Context(), store)).Ideas[0]; got.State != failed {
		t.Errorf("idea = %+v", got)
	}
}

func TestWriteJSONKeepsTheIdeasWhenClaudeFails(t *testing.T) {
	store, must := repository(t), must(t)
	must(store.add("idea"))
	must(store.update(func(list *List) error {
		list.Ideas[0].Agent, list.Ideas[0].State = "claude", working
		return nil
	}))
	var output bytes.Buffer
	if err := (Agents{Claude: "/nowhere/claude"}).WriteJSON(t.Context(), &output, Request{Kind: "list", Folder: store.folder}); err != nil {
		t.Fatal(err)
	}
	var got ideasJSON
	if err := json.Unmarshal(output.Bytes(), &got); err != nil || len(got.Ideas) != 1 || got.Notice == "" {
		t.Errorf("list = %+v, %v", got, err)
	}
}
