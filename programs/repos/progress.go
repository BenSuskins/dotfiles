package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/clipperhouse/displaywidth"
	"golang.org/x/term"
)

type event struct {
	index   int
	started time.Time
	result  result
}

func runWorkers(ctx context.Context, targets []repository, jobs int, work operation) <-chan event {
	// Each target emits at most two events. Workers can finish if the renderer exits early.
	events := make(chan event, 2*len(targets))
	go func() {
		defer close(events)
		var workers sync.WaitGroup
		var next atomic.Int64
		for range min(jobs, len(targets)) {
			workers.Go(func() {
				for ctx.Err() == nil {
					index := int(next.Add(1) - 1)
					if index >= len(targets) {
						return
					}
					events <- event{index: index, started: time.Now()}
					outcome := work(ctx, targets[index])
					if ctx.Err() != nil && outcome.status == failed {
						outcome.status = canceled
					}
					events <- event{index: index, result: outcome}
				}
			})
		}
		workers.Wait()
	}()
	return events
}

type progress struct {
	targets  []repository
	events   <-chan event
	results  map[int]result
	active   map[int]time.Time
	widths   int
	terminal bool
	color    bool
	frame    int
	done     bool
}

type finished struct{}
type tick struct{}

func run(ctx context.Context, output io.Writer, targets []repository, jobs int, work operation) error {
	if len(targets) == 0 {
		fmt.Fprintln(output, "No Git checkouts found.")
		return nil
	}
	file, isFile := output.(*os.File)
	terminal := isFile && term.IsTerminal(int(file.Fd())) && os.Getenv("TERM") != "dumb"
	_, noColor := os.LookupEnv("NO_COLOR")
	model := &progress{
		targets: targets, results: make(map[int]result), active: make(map[int]time.Time),
		terminal: terminal, color: terminal && !noColor,
	}
	start := time.Now()
	if terminal {
		width, _, _ := term.GetSize(int(file.Fd()))
		for _, target := range targets {
			model.widths = max(model.widths, displaywidth.String(safeText(target.name)))
		}
		model.widths = min(model.widths, max(12, width/3))
		fmt.Fprintf(output, "%-*s  %s\n", model.widths, "REPOSITORY", "BRANCH / RESULT")
	}
	workerContext, cancel := context.WithCancel(ctx)
	defer cancel()
	model.events = runWorkers(workerContext, targets, jobs, work)
	if terminal {
		program := tea.NewProgram(model, tea.WithInput(nil), tea.WithOutput(output), tea.WithoutSignalHandler())
		if _, err := program.Run(); err != nil {
			cancel()
			for message := range model.events {
				if message.started.IsZero() {
					model.results[message.index] = message.result
				}
			}
			return err
		}
	} else {
		for message := range model.events {
			if message.started.IsZero() {
				model.results[message.index] = message.result
			}
		}
		for index := range targets {
			if result, found := model.results[index]; found {
				fmt.Fprintln(output, model.row(index, result))
			}
		}
	}
	return model.summary(ctx, output, start)
}

func (model *progress) Init() tea.Cmd {
	return tea.Batch(model.nextEvent, spinnerTick())
}

func (model *progress) nextEvent() tea.Msg {
	message, open := <-model.events
	if !open {
		return finished{}
	}
	return message
}

func spinnerTick() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return tick{} })
}

func (model *progress) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case finished:
		model.done = true
		return model, tea.Quit
	case tick:
		model.frame++
		return model, spinnerTick()
	case event:
		if !message.started.IsZero() {
			model.active[message.index] = message.started
			return model, model.nextEvent
		}
		delete(model.active, message.index)
		model.results[message.index] = message.result
		return model, tea.Sequence(tea.Println(model.row(message.index, message.result)), model.nextEvent)
	}
	return model, nil
}

func (model *progress) View() tea.View {
	if model.done || len(model.results) == len(model.targets) {
		return tea.NewView("")
	}
	var lines []string
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	active := make([]int, 0, len(model.active))
	for index := range model.active {
		active = append(active, index)
	}
	slices.Sort(active)
	for _, index := range active {
		lines = append(lines, fmt.Sprintf("%s %s · %s", frames[model.frame%len(frames)],
			safeText(model.targets[index].name), time.Since(model.active[index]).Truncate(time.Second)))
	}
	lines = append(lines, fmt.Sprintf("%d of %d complete", len(model.results), len(model.targets)))
	return tea.NewView(strings.Join(lines, "\n"))
}

func (model *progress) row(index int, result result) string {
	name := safeText(model.targets[index].name)
	if model.terminal {
		name = padName(name, model.widths)
	}
	parts := []string{name}
	if result.branch != "" {
		parts = append(parts, safeText(result.branch))
	}
	if result.detail != "" {
		parts = append(parts, model.style(string(result.status), result.status)+" · "+safeText(result.detail))
	}
	for _, note := range result.notes {
		parts = append(parts, "\n  "+safeText(note))
	}
	return strings.Join(parts, "  ")
}

func (model *progress) summary(ctx context.Context, output io.Writer, start time.Time) error {
	counts := map[outcome]int{}
	for index := range model.targets {
		item, found := model.results[index]
		if !found {
			item = result{status: canceled, detail: "Not started"}
			model.results[index] = item
		}
		counts[item.status]++
	}
	fmt.Fprintf(output, "\nFinished in %s · %s · %s · %s",
		time.Since(start).Round(time.Millisecond),
		model.style(fmt.Sprintf("%d succeeded", counts[ok]), ok),
		model.style(fmt.Sprintf("%d skipped", counts[skipped]), skipped),
		model.style(fmt.Sprintf("%d failed", counts[failed]), failed))
	if counts[canceled] > 0 {
		fmt.Fprintf(output, " · %d canceled", counts[canceled])
	}
	fmt.Fprintln(output)
	for index, repo := range model.targets {
		result := model.results[index]
		if result.status != ok {
			fmt.Fprintf(output, "  %s  %s  %s\n", model.style(string(result.status), result.status),
				safeText(repo.name), safeText(result.detail))
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if counts[failed] > 0 {
		return errFailed
	}
	return nil
}

func (model *progress) style(text string, status outcome) string {
	if !model.color {
		return text
	}
	code := map[outcome]string{ok: "32", skipped: "33", failed: "31", canceled: "33"}[status]
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func padName(name string, width int) string {
	name = displaywidth.TruncateString(name, width, "…")
	return name + strings.Repeat(" ", width-displaywidth.String(name))
}

func safeText(value string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, value)
}
