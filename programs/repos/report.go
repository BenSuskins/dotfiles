package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/clipperhouse/displaywidth"
)

// tone says what a color means, as in the Rex blocks. See "The look of a list"
// in programs/rex/AGENTS.md.
type tone int

const (
	plain   tone = iota
	neutral      // nothing to say
	info         // can go on without the person
	good         // finished or ready
	warning      // waits for the person
	bad          // failed or blocked
)

const separator = " · "

// The neon colors of programs/rex/blocks/rex_look.lua, and the nearest ones of
// terminals without true color.
var (
	neon  = map[tone]string{neutral: "38;2;125;133;144", info: "38;2;0;229;255", good: "38;2;100;255;53", warning: "38;2;255;230;0", bad: "38;2;255;71;126"}
	basic = map[tone]string{neutral: "90", info: "36", good: "32", warning: "33", bad: "31"}
	icons = map[tone]string{neutral: "○", info: "↓", good: "✓", warning: "●", bad: "×"}
)

type theme struct {
	color bool
	neon  bool
	width int
}

func (look theme) paint(text string, tone tone, bold bool) string {
	palette := basic
	if look.neon {
		palette = neon
	}
	code := palette[tone]
	if bold {
		code = strings.TrimSuffix("1;"+code, ";")
	}
	if !look.color || code == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

type span struct {
	text string
	tone tone
	bold bool
	link string
}

type entry struct {
	name string
	result
}

// page holds the lines that a command prints to a terminal at the end. Quiet
// repositories come first, and problems last, next to the prompt.
type page struct {
	theme
	lines   []string
	entries []entry
	elapsed time.Duration
}

// view draws the results of one command on a page.
type view func(*page)

func (p *page) gap() {
	if len(p.lines) > 0 && p.lines[len(p.lines)-1] != "" {
		p.lines = append(p.lines, "")
	}
}

// add wraps at words, and indents the lines after the first.
func (p *page) add(indent int, spans ...span) {
	var line strings.Builder
	column := 0
	for _, span := range spans {
		for piece := range strings.SplitAfterSeq(safeText(span.text), " ") {
			if p.width > 0 && column > indent && column+displaywidth.String(strings.TrimRight(piece, " ")) > p.width {
				p.lines = append(p.lines, strings.TrimRight(line.String(), " "))
				line.Reset()
				line.WriteString(strings.Repeat(" ", indent))
				column = indent
			}
			column += displaywidth.String(piece)
			if piece = p.paint(piece, span.tone, span.bold); span.link != "" {
				piece = terminalLink(piece, span.link)
			}
			line.WriteString(piece)
		}
	}
	p.lines = append(p.lines, strings.TrimRight(line.String(), " "))
}

func icon(tone tone, symbol string) span {
	if symbol == "" {
		symbol = icons[tone]
	}
	return span{text: " " + symbol + " ", tone: tone, bold: true}
}

// because splits a detail into its reason, in color, and the quiet rest.
func because(detail string, tone tone) []span {
	reason, rest, found := strings.Cut(detail, separator)
	if tone == info || tone == good {
		tone = neutral
	}
	spans := []span{{text: reason, tone: tone}}
	if found {
		spans = append(spans, span{text: separator + rest, tone: neutral})
	}
	return spans
}

// row puts the name and the reason on one line, with the reasons aligned.
func (p *page) row(tone tone, name string, width int, detail string) {
	p.add(width+5, append([]span{icon(tone, ""), {text: pad(name, width) + "  "}}, because(detail, tone)...)...)
}

// card puts the reason below the title.
func (p *page) card(tone tone, symbol, title string, reason ...span) {
	p.add(3, icon(tone, symbol), span{text: title})
	p.add(3, append([]span{{text: "   "}}, reason...)...)
}

// take removes the entries that match, and returns them by name.
func (p *page) take(matches func(entry) bool) []entry {
	var taken []entry
	p.entries = slices.DeleteFunc(p.entries, func(item entry) bool {
		if matches(item) {
			taken = append(taken, item)
			return true
		}
		return false
	})
	slices.SortStableFunc(taken, func(a, b entry) int { return strings.Compare(a.name, b.name) })
	return taken
}

func withStatus(status outcome) func(entry) bool {
	return func(item entry) bool { return item.status == status }
}

// fold puts all quiet repositories on one line. A single checkout keeps its name.
func (p *page) fold(tone tone, summary func(int) string) {
	total := len(p.entries)
	quiet := p.take(func(item entry) bool { return item.quiet })
	if total == 1 && len(quiet) == 1 {
		p.row(tone, quiet[0].name, displaywidth.String(quiet[0].name), quiet[0].detail)
	} else if len(quiet) > 0 {
		p.add(3, icon(tone, ""), span{text: summary(len(quiet)), tone: neutral})
	}
}

// problems lists what was skipped or failed, and returns how many there are.
func (p *page) problems() (int, int) {
	skips, failures := p.take(withStatus(skipped)), p.take(withStatus(failed))
	if len(skips)+len(failures) > 0 {
		p.gap()
	}
	for _, item := range skips {
		p.card(warning, "", item.name, span{text: "Skipped", tone: warning}, span{text: separator + item.detail, tone: neutral})
	}
	for _, item := range failures {
		p.card(bad, "", item.name, span{text: "Failed", tone: bad}, span{text: separator + item.detail, tone: neutral})
	}
	return len(skips), len(failures)
}

// total prints the counts that are not empty, and how long the command took.
func (p *page) total(counts ...span) {
	counts = append(counts, span{text: count(len(p.take(withStatus(canceled))), "canceled"), tone: warning},
		span{text: fmt.Sprintf("%.1fs", p.elapsed.Seconds()), tone: neutral})
	spans := []span{{text: " "}}
	for _, item := range counts {
		if item.text == "" {
			continue
		}
		if len(spans) > 1 {
			spans = append(spans, span{text: separator, tone: neutral})
		}
		spans = append(spans, item)
	}
	p.gap()
	p.add(1, spans...)
}

func nameWidth(entries []entry) int {
	width := 0
	for _, item := range entries {
		width = max(width, displaywidth.String(safeText(item.name)))
	}
	return width
}

func upToDate(number int) string {
	return fmt.Sprintf("%d up to date", number)
}

func viewBranches(p *page) {
	branches := p.take(withStatus(ok))
	width := nameWidth(branches)
	for _, item := range branches {
		tone := plain
		if item.branch == "main" || item.branch == "master" {
			tone = neutral
		}
		p.add(width+3, span{text: " " + pad(item.name, width) + "  "}, span{text: item.branch, tone: tone})
	}
	p.problems()
}

func viewUpdates(p *page) {
	p.fold(good, upToDate)
	updated := p.take(withStatus(ok))
	width := nameWidth(updated)
	for _, item := range updated {
		p.row(good, item.name, width, item.detail)
	}
	skips, failures := p.problems()
	p.total(span{text: count(len(updated), "updated")}, span{text: count(skips, "skipped"), tone: warning},
		span{text: count(failures, "failed"), tone: bad})
}

func viewStatus(p *page) {
	p.fold(good, upToDate)
	p.gap()
	var groups [][]entry
	for _, tone := range []tone{info, warning, bad} {
		groups = append(groups, p.take(func(item entry) bool { return item.tone == tone }))
	}
	width := nameWidth(slices.Concat(groups...))
	for _, group := range groups {
		for _, item := range group {
			p.row(item.tone, item.name, width, item.detail)
		}
	}
	_, failures := p.problems()
	needs := "need you"
	if len(groups[1]) == 1 {
		needs = "needs you"
	}
	p.total(span{text: count(len(groups[0]), "to pull")}, span{text: count(len(groups[1]), needs), tone: warning},
		span{text: count(len(groups[2])+failures, "to fix"), tone: bad})
}

func viewPullRequests(p *page) {
	p.fold(neutral, func(number int) string {
		if number == 1 {
			return "1 repo has no open pull requests"
		}
		return fmt.Sprintf("%d repos have no open pull requests", number)
	})
	p.gap()
	type card struct {
		pull openPullRequest
		name string
	}
	groups := make([][]card, len(pullStates))
	for _, item := range p.take(withStatus(ok)) {
		for _, pull := range item.pullRequests {
			state, _ := pull.state()
			groups[state] = append(groups[state], card{pull, item.name})
		}
	}
	// What needs work is first in the block, and last here.
	waiting := 0
	for state, group := range slices.Backward(groups) {
		look := pullStates[state]
		for _, item := range group {
			_, reason := item.pull.state()
			tone := look.tone
			if tone == info {
				tone = neutral
			}
			p.card(look.tone, look.icon, item.pull.Title, span{text: reason, tone: tone}, span{text: separator, tone: neutral},
				span{text: fmt.Sprintf("%s #%d", item.name, item.pull.Number), tone: neutral, link: item.pull.URL})
		}
		if pullState(state) != needsWork && pullState(state) != readyToMerge {
			waiting += len(group)
		}
	}
	skips, failures := p.problems()
	p.total(span{text: count(waiting, "waiting")}, span{text: count(len(groups[readyToMerge]), "ready to merge"), tone: good},
		span{text: count(len(groups[needsWork]), "to fix"), tone: bad},
		span{text: count(skips, "skipped"), tone: warning}, span{text: count(failures, "failed"), tone: bad})
}

func viewCleanup(p *page) {
	p.fold(good, func(number int) string {
		if number == 1 {
			return "1 repo has nothing to clean up"
		}
		return fmt.Sprintf("%d repos have nothing to clean up", number)
	})
	type row struct {
		cleanup
		repository string
	}
	groups := map[cleanupAction][]row{}
	repositories, names := 0, 0
	for _, item := range p.entries {
		for _, found := range item.cleanups {
			groups[found.action] = append(groups[found.action], row{found, item.name})
			repositories = max(repositories, displaywidth.String(safeText(item.name)))
			names = max(names, displaywidth.String(safeText(found.name)))
		}
	}
	for _, section := range []struct {
		action cleanupAction
		title  string
		tone   tone
	}{{keep, "Keeping", neutral}, {removable, "Can remove", good}, {removed, "Removed", good}, {stuck, "Could not remove", bad}} {
		rows := groups[section.action]
		if len(rows) == 0 {
			continue
		}
		p.gap()
		p.add(1, span{text: " " + section.title, tone: neutral, bold: true})
		for _, item := range rows {
			tone := section.tone
			if item.edited {
				tone = warning
			}
			p.row(tone, pad(item.repository, repositories)+"  "+item.name, repositories+2+names, item.reason)
		}
	}
	skips, failures := p.problems()
	p.take(withStatus(ok))
	p.total(span{text: count(len(groups[removable]), "can go"), tone: good}, span{text: count(len(groups[removed]), "removed"), tone: good},
		span{text: count(len(groups[keep]), "kept")}, span{text: count(skips, "skipped"), tone: warning},
		span{text: count(failures, "failed"), tone: bad})
	if len(groups[removable]) > 0 {
		p.add(1, span{text: " To remove them, run ", tone: neutral}, span{text: "repos prune --delete", tone: info})
	}
}

func pad(text string, width int) string {
	text = safeText(text)
	return text + strings.Repeat(" ", max(0, width-displaywidth.String(text)))
}

func safeText(value string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, value)
}
