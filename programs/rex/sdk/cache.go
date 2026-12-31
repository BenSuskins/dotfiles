package sdk

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Cache keeps the last complete list on disk, so a plugin can show it before
// its live request completes. It is private to the user and best effort: a
// problem with the file never fails a plugin.
type Cache struct {
	Path string // An empty path turns the cache off.
}

type snapshot struct {
	Scope string
	List  List
}

// Read returns the saved list, or nil if it belongs to another scope. An empty
// scope matches nothing.
func (cache Cache) Read(scope string) *List {
	if cache.Path == "" || scope == "" {
		return nil
	}
	contents, err := os.ReadFile(cache.Path)
	if err != nil {
		return nil
	}
	var saved snapshot
	if err := json.Unmarshal(contents, &saved); err != nil || saved.Scope != scope || saved.List.UpdatedAt.IsZero() {
		return nil
	}
	return &saved.List
}

// Write replaces the saved list. Set List.UpdatedAt first, because Read ignores
// a list without it.
func (cache Cache) Write(scope string, list List) {
	if cache.Path == "" || scope == "" {
		return
	}
	directory := filepath.Dir(cache.Path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return
	}
	file, err := os.CreateTemp(directory, ".list-*")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	encodeError := json.NewEncoder(file).Encode(snapshot{Scope: scope, List: list})
	closeError := file.Close()
	if encodeError == nil && closeError == nil {
		_ = os.Rename(file.Name(), cache.Path)
	}
}
