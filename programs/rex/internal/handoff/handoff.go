// Package handoff gives work to Claude Code: to a background session of its
// own, or to the coordinator of a repository.
package handoff

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/claude"
)

// Work is what a session gets.
type Work struct {
	ID    string `json:"id,omitempty"` // The background session, from Start.
	Name  string `json:"name"`
	Brief string `json:"brief"`
}

// Start runs a background session on the work, in the folder. If a session
// with the identifier in its name is there already, it returns that one. An
// empty identifier always starts a new session.
func Start(ctx context.Context, program, folder, identifier string, work Work) (Work, error) {
	if program == "" {
		return Work{}, errors.New("the Claude Code program is not set")
	}
	if identifier != "" {
		threads, err := claude.Threads(ctx, program)
		if err != nil {
			return Work{}, err
		}
		for _, thread := range threads {
			if project, _ := thread.Project(); project == folder && claude.Mentions(thread.Name, identifier) {
				work.ID, work.Name = thread.ID, thread.Name
				return work, nil
			}
		}
	}
	var err error
	work.ID, err = claude.Start(ctx, program, folder, work.Name, work.Brief)
	return work, err
}

// Folder is a repository that Claude can work in.
type Folder struct {
	Name string `json:"name"` // Relative to the workspace.
	Path string `json:"path"`
	Only bool   `json:"only"` // The work belongs here, so there is nothing to choose.
}

// Folders lists the repositories in the workspace, at most two levels deep.
func Folders(workspace string) ([]Folder, error) {
	if workspace == "" {
		return nil, errors.New("no workspace folder is set")
	}
	var folders []Folder
	err := filepath.WalkDir(workspace, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			if path == workspace {
				return err
			}
			return nil // An unreadable folder hides only itself.
		}
		name, _ := filepath.Rel(workspace, path)
		if name == "." {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") {
			return fs.SkipDir
		}
		// In a linked worktree, .git is a file.
		if git, err := os.Stat(filepath.Join(path, ".git")); err == nil {
			if git.IsDir() {
				folders = append(folders, Folder{Name: name, Path: path})
			}
			return fs.SkipDir
		}
		if strings.Count(name, string(filepath.Separator)) >= 1 {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(folders) == 0 {
		return nil, fmt.Errorf("no repositories in %s", workspace)
	}
	return folders, nil
}

// FolderOf finds the clone of a GitHub repository, such as acme/shop, by its
// remotes. The folder can have any name.
func FolderOf(ctx context.Context, workspace, repository string) (Folder, error) {
	folders, err := Folders(workspace)
	if err != nil {
		return Folder{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	remote := regexp.MustCompile(`(?im)github\.com[^:/\s]*(:\d+)?[:/]` + regexp.QuoteMeta(repository) + `(\.git)?/?$`)
	for _, folder := range folders {
		// It exits with 1 if there are no remotes.
		output, _ := exec.CommandContext(ctx, "git", "-C", folder.Path, "config", "--get-regexp", `^remote\..*\.url$`).Output()
		if remote.Match(output) {
			folder.Only = true
			return folder, nil
		}
	}
	return Folder{}, fmt.Errorf("%s is not in %s. Clone it there first", repository, workspace)
}
