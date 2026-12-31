package pullrequests

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Progress is what the reviewer did before sending the review. It is not in the
// cache directory, because macOS may empty that and comments cannot be fetched again.
type Progress struct {
	Viewed   map[string]string `json:"viewed"` // Path to the SHA that was viewed.
	Comments []Comment         `json:"comments"`
}

func progressPath(rawURL string) (string, error) {
	pull, _, err := endpoints(rawURL)
	if err != nil {
		return "", err
	}
	directory := os.Getenv("XDG_STATE_HOME")
	if directory == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		directory = filepath.Join(home, ".local", "state")
	}
	name := strings.ReplaceAll(strings.TrimPrefix(pull, "repos/"), "/", "_") + ".json"
	return filepath.Join(directory, "rex-prs", name), nil
}

func loadProgress(rawURL string) (Progress, error) {
	empty := Progress{Viewed: map[string]string{}, Comments: []Comment{}}
	path, err := progressPath(rawURL)
	if err != nil {
		return empty, err
	}
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return empty, nil
	} else if err != nil {
		return empty, err
	}
	saved := empty
	if err := json.Unmarshal(content, &saved); err != nil {
		return empty, err
	}
	return saved, nil
}

// SaveProgress replaces the saved progress of one pull request.
func SaveProgress(rawURL string, progress Progress) error {
	path, err := progressPath(rawURL)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	content, err := json.Marshal(progress)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".progress-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(content)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// moveTo finds the line of each comment in a newer diff. A comment whose line is
// gone keeps line zero, so nothing that was written gets lost.
func (progress Progress) moveTo(files []ReviewFile) Progress {
	moved := Progress{Viewed: progress.Viewed, Comments: []Comment{}}
	if moved.Viewed == nil {
		moved.Viewed = map[string]string{}
	}
	byPath := make(map[string][]Line)
	for _, file := range files {
		byPath[file.Path] = file.Lines
	}
	for _, comment := range progress.Comments {
		var matches []int
		found := 0
		for _, line := range byPath[comment.Path] {
			number := line.New
			if comment.Side == "LEFT" {
				number = line.Old
			}
			if line.Kind == "@" || number == 0 || line.plain() != comment.Code {
				continue
			}
			matches = append(matches, number)
			if number == comment.Line {
				found = number
			}
		}
		if found == 0 && len(matches) == 1 {
			found = matches[0]
		}
		comment.Line = found
		moved.Comments = append(moved.Comments, comment)
	}
	return moved
}
