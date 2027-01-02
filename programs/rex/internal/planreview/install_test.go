package planreview

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallHook(t *testing.T) {
	const program = "/it's here/rex-plans"
	path := filepath.Join(t.TempDir(), "claude", "settings.json")
	if err := InstallHook(path, program); err != nil {
		t.Fatal(err)
	}
	mine := `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done && true"}]}]},"env":{"A":"<1>"}}`
	if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	var first string
	for range 2 {
		if err := InstallHook(path, program); err != nil {
			t.Fatal(err)
		}
		contents, _ := os.ReadFile(path)
		if first == "" {
			first = string(contents)
		} else if first != string(contents) {
			t.Errorf("installing again changed the file to %s", contents)
		}
	}
	if count := strings.Count(first, "rex-plans"); count != 3 || !strings.Contains(first, "say done && true") {
		t.Errorf("got %d hooks in %s", count, first)
	}
	if err := InstallHook(path, ""); err != nil {
		t.Fatal(err)
	}
	contents, _ := os.ReadFile(path)
	var compact bytes.Buffer
	_ = json.Compact(&compact, contents)
	if compact.String() != mine {
		t.Errorf("without the hook, got %s", compact.String())
	}
}

func TestInstallHookLeavesABrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	broken := []byte("{ // a comment\n}")
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := InstallHook(path, "/rex-plans"); err == nil {
		t.Error("accepted a broken file")
	}
	if contents, _ := os.ReadFile(path); !bytes.Equal(contents, broken) {
		t.Errorf("changed it to %s", contents)
	}
}

func TestSameHookTwice(t *testing.T) {
	plan := Plan{}
	plan.present("# Plan", "/shop", "", os.Getppid()) // Another process that is alive.
	if !plan.arrivedTwice("# Plan") || plan.arrivedTwice("# Other") {
		t.Error("only the same plan from another hook is a second one")
	}
	plan.State = revising
	if plan.arrivedTwice("# Plan") {
		t.Error("the same plan after an answer is a new version")
	}
}
