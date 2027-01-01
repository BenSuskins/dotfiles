package main

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	untrackedFiles = regexp.MustCompile(`(?s)untracked working tree files would be (?:overwritten|removed) by \w+:\n(.*?)\n\S`)
	changedFiles   = regexp.MustCompile(`(?s)local changes to the following files would be overwritten by \w+:\n(.*?)\n\S`)
	unknownHost    = regexp.MustCompile(`Could not resolve host(?:name)?:? ([\w.-]+)`)
	goneRef        = regexp.MustCompile(`couldn't find remote ref (?:refs/heads/)?(\S+)`)
	gitPrefix      = regexp.MustCompile(`^git [\w-]+: exit status \d+: `)
)

// plainReason says in a few words why Git failed. Errors it does not know keep
// all their text except Git's hints.
func plainReason(message string) string {
	if match := changedFiles.FindStringSubmatch(message + "\n."); match != nil {
		return "your edits to " + fileNames(match[1]) + " would be overwritten"
	}
	if match := untrackedFiles.FindStringSubmatch(message + "\n."); match != nil {
		return "untracked " + fileNames(match[1]) + " would be overwritten"
	}
	if match := unknownHost.FindStringSubmatch(message); match != nil {
		return "could not reach " + match[1]
	}
	if match := goneRef.FindStringSubmatch(message); match != nil {
		return match[1] + " no longer exists on the remote"
	}
	switch {
	case strings.Contains(message, "Permission denied (publickey"):
		return "the remote refused your SSH key"
	case strings.Contains(message, "terminal prompts disabled"):
		return "the remote needs you to sign in"
	}
	var lines []string
	for line := range strings.Lines(gitPrefix.ReplaceAllString(message, "")) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "hint:") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, " ")
}

func fileNames(list string) string {
	names := strings.Split(strings.TrimSpace(list), "\n")
	if len(names) == 1 {
		return names[0]
	}
	return fmt.Sprintf("%d files", len(names))
}
