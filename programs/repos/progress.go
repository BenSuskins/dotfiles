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
	targets []repository
	events  <-chan event
	results map[int]result
	active  map[int]time.Time
	widths  int
	theme   theme
	frame   int
	done    bool
}

type finished struct{}
type tick struct{}

func run(ctx context.Context, output io.Writer, targets []repository, jobs int, work operation, show view) error {
	if len(targets) == 0 {
		fmt.Fprintln(output, "No Git checkouts found.")
		return nil
	}
	file, isFile := output.(*os.File)
	terminal := isFile && term.IsTerminal(int(file.Fd())) && os.Getenv("TERM") != "dumb"
	_, noColor := os.LookupEnv("NO_COLOR")
	model := &progress{
		targets: targets, results: make(map[int]result), active: make(map[int]time.Time),
		theme: theme{color: terminal && !noColor, neon: slices.Contains([]string{"truecolor", "24bit"}, os.Getenv("COLORTERM"))},
	}
	for _, target := range targets {
		model.widths = max(model.widths, displaywidth.String(safeText(target.name)))
	}
	start := time.Now()
	if terminal {
		model.theme.width, _, _ = term.GetSize(int(file.Fd()))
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
	}
	entries := make([]entry, len(targets))
	for index, target := range targets {
		outcome, found := model.results[index]
		if !found {
			outcome = result{status: canceled, detail: "Not started"}
		}
		entries[index] = entry{name: target.name, result: outcome}
	}
	elapsed := time.Since(start)
	var failures bool
	for _, item := range entries {
		failures = failures || item.status == failed
	}
	if terminal {
		report := &page{theme: model.theme, entries: entries, elapsed: elapsed}
		show(report)
		fmt.Fprintln(output, strings.Join(report.lines, "\n"))
	} else {
		writePlain(output, entries, elapsed)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if failures {
		return errFailed
	}
	return nil
}

// writePlain prints every repository on its own line, for pipes and scripts.
func writePlain(output io.Writer, entries []entry, elapsed time.Duration) {
	counts := map[outcome]int{}
	for _, item := range entries {
		counts[item.status]++
		parts := []string{item.name, item.branch, string(item.status), item.detail}
		parts = slices.DeleteFunc(parts, func(part string) bool { return part == "" })
		fmt.Fprintln(output, safeText(strings.Join(parts, "  ")))
		for _, pull := range item.pullRequests {
			_, reason := pull.state()
			fmt.Fprintln(output, safeText(fmt.Sprintf("  #%d %s  %s  %s", pull.Number, pull.Title, reason, pull.URL)))
		}
		for _, found := range item.cleanups {
			fmt.Fprintln(output, safeText("  "+found.String()))
		}
	}
	fmt.Fprintf(output, "\nFinished in %s  %d succeeded  %d skipped  %d failed", elapsed.Round(time.Millisecond),
		counts[ok], counts[skipped], counts[failed])
	if counts[canceled] > 0 {
		fmt.Fprintf(output, "  %d canceled", counts[canceled])
	}
	fmt.Fprintln(output)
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
	case tea.WindowSizeMsg:
		model.theme.width = message.Width
		return model, nil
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
		return model, model.nextEvent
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
		lines = append(lines, " "+model.theme.paint(frames[model.frame%len(frames)], info, false)+" "+pad(model.targets[index].name, model.widths)+
			model.theme.paint("  "+time.Since(model.active[index]).Truncate(time.Second).String(), neutral, false))
	}
	lines = append(lines, model.theme.paint(fmt.Sprintf(" %d of %d done", len(model.results), len(model.targets)), neutral, false))
	return tea.NewView(strings.Join(lines, "\n"))
}
