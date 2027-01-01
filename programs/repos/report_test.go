package main

import (
	"strings"
	"testing"
	"time"
)

func draw(show view, width int, entries ...entry) string {
	report := &page{theme: theme{width: width}, entries: entries, elapsed: 700 * time.Millisecond}
	show(report)
	return "\n" + strings.Join(report.lines, "\n") + "\n"
}

func TestViews(t *testing.T) {
	quiet := result{status: ok, quiet: true, detail: "Up to date"}
	rollup := func(state string) *pullRequestCheckState { return &pullRequestCheckState{State: state} }
	for _, test := range []struct {
		name    string
		show    view
		width   int
		entries []entry
		want    string
	}{
		{"problems come last", viewUpdates, 80, []entry{
			{"infra", result{status: failed, detail: "diverged, 1 to push and 2 to pull"}},
			{"admin", quiet},
			{"shop", result{status: ok, detail: "12 new commits"}},
			{"notes", result{status: skipped, detail: "scratch is not pushed yet"}},
			{"api", result{status: ok, detail: "3 new commits"}},
			{"docs", quiet},
		}, `
 ✓ 2 up to date
 ✓ api   3 new commits
 ✓ shop  12 new commits

 ● notes
   Skipped · scratch is not pushed yet
 × infra
   Failed · diverged, 1 to push and 2 to pull

 2 updated · 1 skipped · 1 failed · 0.7s
`},
		{"one checkout keeps its name", viewUpdates, 80, []entry{{"admin", quiet}}, `
 ✓ admin  Up to date

 0.7s
`},
		{"canceled repositories are counted", viewUpdates, 80, []entry{{"admin", quiet}, {"api", result{status: canceled}}}, `
 ✓ 1 up to date

 1 canceled · 0.7s
`},
		{"long reasons wrap at words", viewUpdates, 30, []entry{{"api", result{status: failed, detail: "could not reach github.com from here"}}}, `
 × api
   Failed · could not reach
   github.com from here

 1 failed · 0.7s
`},
		{"status", viewStatus, 80, []entry{
			{"infra", result{status: ok, tone: bad, detail: "Diverged · 1 to push, 2 to pull"}},
			{"blog", result{status: ok, tone: warning, detail: "2 to push"}},
			{"admin", quiet},
			{"api", result{status: ok, tone: info, detail: "3 to pull"}},
			{"web", result{status: failed, tone: bad, detail: "Not checked · could not reach github.com"}},
		}, `
 ✓ 1 up to date

 ↓ api    3 to pull
 ● blog   2 to push
 × infra  Diverged · 1 to push, 2 to pull
 × web    Not checked · could not reach github.com

 1 to pull · 1 needs you · 2 to fix · 0.7s
`},
		{"pull requests", viewPullRequests, 80, []entry{
			{"docs", quiet},
			{"shop", result{status: ok, pullRequests: []openPullRequest{
				{Number: 88, Title: "Fix login", Mergeable: "CONFLICTING", ReviewDecision: "REVIEW_REQUIRED", StatusCheckRollup: rollup("FAILURE")},
				{Number: 84, Title: "Dark theme", ReviewDecision: "APPROVED", StatusCheckRollup: rollup("SUCCESS")},
				{Number: 79, Title: "Update library", ReviewDecision: "REVIEW_REQUIRED"},
			}}},
			{"api", result{status: ok, pullRequests: []openPullRequest{{Number: 52, Title: "Search", StatusCheckRollup: rollup("PENDING")}}}},
		}, `
 ○ 1 repo has no open pull requests

 ◌ Update library
   Waiting for review · shop #79
 ◷ Search
   Waiting for CI · api #52
 ✓ Dark theme
   Ready to merge · shop #84
 × Fix login
   CI failed · conflicts · shop #88

 2 waiting · 1 ready to merge · 1 to fix · 0.7s
`},
		{"cleanup", viewCleanup, 80, []entry{
			{"api", result{status: ok, cleanups: []cleanup{{action: removable, name: "search", reason: "Merged"}}}},
			{"docs", quiet},
			{"shop", result{status: ok, cleanups: []cleanup{
				{action: removable, name: "origin/old", reason: "Deleted on the remote"},
				{action: keep, name: "cart", reason: "Uncommitted changes", edited: true},
			}}},
		}, `
 ✓ 1 repo has nothing to clean up

 Keeping
 ● shop  cart        Uncommitted changes

 Can remove
 ✓ api   search      Merged
 ✓ shop  origin/old  Deleted on the remote

 2 can go · 1 kept · 0.7s
 To remove them, run repos prune --delete
`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := draw(test.show, test.width, test.entries...); got != test.want {
				t.Errorf("got:%s\nwant:%s", got, test.want)
			}
		})
	}
}

func TestPlainReason(t *testing.T) {
	for message, want := range map[string]string{
		"git merge: exit status 1: error: Your local changes to the following files would be overwritten by merge:\n\tcart.go\nPlease commit your changes or stash them before you merge.\nAborting": "your edits to cart.go would be overwritten",
		"git merge: exit status 1: error: Your local changes to the following files would be overwritten by merge:\n\ta\n\tb\nPlease commit your changes":                                            "your edits to 2 files would be overwritten",
		"git merge: exit status 1: error: The following untracked working tree files would be overwritten by merge:\n\tnew.go\nPlease move or remove them":                                           "untracked new.go would be overwritten",
		"git fetch: exit status 128: ssh: Could not resolve hostname github.com: nodename nor servname provided\nfatal: Could not read from remote repository.":                                      "could not reach github.com",
		"git fetch: exit status 128: fatal: unable to access 'https://github.com/a/b/': Could not resolve host: github.com":                                                                          "could not reach github.com",
		"git fetch: exit status 128: fatal: couldn't find remote ref refs/heads/topic":                                                                                                               "topic no longer exists on the remote",
		"git fetch: exit status 1: hint: try this\nerror: something new\nfatal: gave up":                                                                                                             "error: something new fatal: gave up",
	} {
		if got := plainReason(message); got != want {
			t.Errorf("plainReason(%q) = %q, want %q", message, got, want)
		}
	}
}
