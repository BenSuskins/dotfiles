package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStart(t *testing.T) {
	folder := t.TempDir()
	program := filepath.Join(t.TempDir(), "claude")
	write := func(script string) {
		if err := os.WriteFile(program, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	write(`printf '%s|' "$PWD" "$@" > called; echo 'Starting background service…'; echo 'backgrounded · 7c5dcf5d · ENG-1 Fix'`)
	id, err := Start(t.Context(), program, folder, "ENG-1 Fix", "Do it")
	if err != nil || id != "7c5dcf5d" {
		t.Fatalf("Start() = %q, %v", id, err)
	}
	called, _ := os.ReadFile(filepath.Join(folder, "called"))
	if want := "|--bg|--name|ENG-1 Fix|Do it|"; !strings.HasSuffix(string(called), want) {
		t.Errorf("claude got %q, want %q", called, want)
	}

	write("echo 'Workspace not trusted' >&2; exit 1")
	if _, err := Start(t.Context(), program, folder, "ENG-1 Fix", "Do it"); err == nil || err.Error() != "Workspace not trusted" {
		t.Errorf("error = %v", err)
	}
	write("echo hello")
	if _, err := Start(t.Context(), program, folder, "ENG-1 Fix", "Do it"); err == nil {
		t.Error("output without a session should fail")
	}
}
