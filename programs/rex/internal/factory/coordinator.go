package factory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type coordinator struct {
	store    *Store
	runtime  *codexRuntime
	lifetime context.Context
	workers  sync.WaitGroup
	active   map[string]bool
	done     chan string
}

func randomID(size int) (string, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}

func (coord *coordinator) createRun(ctx context.Context, repository, idea string) (Run, error) {
	idea = strings.TrimSpace(idea)
	if repository == "" || idea == "" {
		return Run{}, errors.New("repository and idea are required")
	}
	repository, err := filepath.Abs(repository)
	if err != nil {
		return Run{}, err
	}
	repository, err = git(ctx, repository, "rev-parse", "--show-toplevel")
	if err != nil {
		return Run{}, err
	}
	remote, err := githubRepository(ctx, repository)
	if err != nil {
		return Run{}, err
	}
	id, err := randomID(8)
	if err != nil {
		return Run{}, err
	}
	token, err := randomID(24)
	if err != nil {
		return Run{}, err
	}
	worktree := filepath.Join(coord.runtime.root, "worktrees", id)
	if err := os.MkdirAll(filepath.Dir(worktree), 0o700); err != nil {
		return Run{}, err
	}
	title := []rune(strings.Join(strings.Fields(idea), " "))
	if len(title) > 80 {
		title = append(title[:77], '…')
	}
	return coord.store.Create(ctx, Run{
		ID: id, Repository: repository, Remote: remote, Idea: idea, Title: string(title),
		Stage: Design, Worktree: worktree, Branch: "factory/" + id, ReportToken: token,
	})
}

func (coord *coordinator) schedule(ctx context.Context) {
	coord.active = make(map[string]bool)
	coord.done = make(chan string)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			coord.workers.Wait()
			return
		case id := <-coord.done:
			delete(coord.active, id)
		case <-tick.C:
			runs, err := coord.store.List(ctx)
			if err != nil {
				slog.Error("load Factory runs", "error", err)
				continue
			}
			for _, run := range runs {
				if coord.active[run.ID] || run.Attention() != "" || run.Stage == Complete {
					continue
				}
				coord.active[run.ID] = true
				coord.workers.Go(func() {
					if err := coord.advance(ctx, run); err != nil && ctx.Err() == nil {
						slog.Error("advance Factory run", "run", run.ID, "error", err)
						if _, saveErr := coord.store.Update(ctx, run.ID, func(current *Run) error {
							if current.Stage == run.Stage && current.Attention() == "" {
								current.Blocker = err.Error()
							}
							return nil
						}); saveErr != nil {
							slog.Error("save Factory blocker", "run", run.ID, "error", saveErr)
						}
					}
					select {
					case coord.done <- run.ID:
					case <-ctx.Done():
					}
				})
			}
		}
	}
}

const reportInstruction = `Use the rex_factory report tool to report a result before ending your turn.
For an interview question, report kind "question" with the question and recommended answer in body, then show it in chat.
When the scope is settled, report kind "brief" with the complete product brief in Markdown.
For an implementation plan, report kind "plan" with Markdown in body and exact verification command argument arrays in checks.
Only the user can approve a brief or plan. Never interpret a chat message as Factory approval.`

func (coord *coordinator) attach(ctx context.Context, run Run, thread string) error {
	_, err := coord.store.Update(ctx, run.ID, func(current *Run) error {
		if current.Thread == "" {
			current.Thread = thread
			return nil
		}
		if current.Thread != thread {
			return errors.New("Codex returned a different interview thread")
		}
		return nil
	})
	return err
}

func (coord *coordinator) talk(ctx context.Context, run Run, prompt string, write bool) (string, error) {
	if err := coord.runtime.start(ctx, run); err != nil {
		return "", err
	}
	return coord.runtime.turn(ctx, run, prompt, write, func(thread string) error {
		return coord.attach(ctx, run, thread)
	})
}

func (coord *coordinator) advance(ctx context.Context, run Run) error {
	switch run.Stage {
	case Design, Planning:
		if err := prepareWorktree(ctx, run); err != nil {
			return err
		}
		prompt := reportInstruction + "\nExplore the repository read-only. Interview me like a grilling skill to expand this idea into a product brief. Ask only for decisions you cannot resolve by inspecting the repository.\nIdea: " + run.Idea
		if run.Stage == Planning {
			prompt = reportInstruction + "\nDesign an implementation plan for this approved brief. Include architecture decisions and the commands to verify the result.\n\n" + run.Current(Brief).Body
		}
		if _, err := coord.talk(ctx, run, prompt, false); err != nil {
			return err
		}
		current, err := coord.store.Get(ctx, run.ID)
		if err != nil {
			return err
		}
		if current.Stage == run.Stage && current.Attention() == "" {
			return errors.New("Codex did not report a question or document. Retry the stage")
		}
		return nil
	case Implement:
		return coord.implement(ctx, run)
	case Review:
		return coord.review(ctx, run)
	case Verify:
		details, passed := verifyCandidate(ctx, run)
		return coord.record(ctx, run, func(current *Run) error {
			if !passed {
				current.RepairAttempts++
			}
			if err := current.RecordVerification(run.Candidate, details, passed); err != nil {
				return err
			}
			return current.stopAfterFailedRepairs(passed)
		})
	case Draft:
		link, err := publishDraft(ctx, run)
		if err != nil {
			return err
		}
		return coord.record(ctx, run, func(current *Run) error {
			return current.OpenedDraft(run.Candidate, link)
		})
	default:
		return fmt.Errorf("unknown stage %q", run.Stage)
	}
}

func (coord *coordinator) record(ctx context.Context, run Run, change func(*Run) error) error {
	_, err := coord.store.Update(ctx, run.ID, func(current *Run) error {
		if current.Stage != run.Stage || current.Blocker != "" {
			return ErrTransition
		}
		return change(current)
	})
	return err
}

func (coord *coordinator) implement(ctx context.Context, run Run) error {
	prompt := "Implement the approved brief and plan in this worktree. Leave the changes for the Factory to commit. Do not push or open a PR. If the approved scope or approach needs a material change, stop and report scope_change or plan_change with the reason using the rex_factory report tool.\n\nBrief:\n" + run.Current(Brief).Body + "\n\nPlan:\n" + run.Current(Plan).Body + "\n\nReview feedback:\n" + run.Review.Details + "\n\nVerification feedback:\n" + run.Verification.Details
	if _, err := coord.talk(ctx, run, prompt, true); err != nil {
		return err
	}
	current, err := coord.store.Get(ctx, run.ID)
	if err != nil {
		return err
	}
	if current.Stage != Implement || current.Attention() != "" {
		return nil
	}
	candidate, err := candidateCommit(ctx, current)
	if err != nil {
		return err
	}
	return coord.record(ctx, run, func(current *Run) error {
		return current.SetCandidate(candidate)
	})
}

func (coord *coordinator) review(ctx context.Context, run Run) error {
	if err := requireCandidate(ctx, run); err != nil {
		return err
	}
	prompt := "Review the candidate diff in this worktree read-only. Compare it with the approved scope and plan. Test results will be collected separately. Respond only with JSON containing the keys passed (boolean) and details (string). Indicate if changes are needed.\n\nBrief:\n" + run.Current(Brief).Body + "\n\nPlan:\n" + run.Current(Plan).Body
	answer, err := coord.talk(ctx, run, prompt, false)
	if err != nil {
		return err
	}
	var evidence struct {
		Passed  *bool
		Details string
	}
	answer = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(answer, "```json"), "```"))
	if err := json.Unmarshal([]byte(answer), &evidence); err != nil || evidence.Passed == nil || evidence.Details == "" {
		return errors.New("Codex did not return a review result. Retry review")
	}
	return coord.record(ctx, run, func(current *Run) error {
		if !*evidence.Passed {
			current.RepairAttempts++
		}
		if err := current.RecordReview(run.Candidate, evidence.Details, *evidence.Passed); err != nil {
			return err
		}
		return current.stopAfterFailedRepairs(*evidence.Passed)
	})
}
