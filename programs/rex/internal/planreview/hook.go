package planreview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

// Claude Code runs the hook when a plan is ready, and shows its own question at
// the same time. The first answer counts. See
// https://code.claude.com/docs/en/hooks for the input and output.
type hookInput struct {
	Event   string          `json:"hook_event_name"`
	Session string          `json:"session_id"`
	Folder  string          `json:"cwd"`
	Input   json.RawMessage `json:"tool_input"`
}

type decision struct {
	Behavior string          `json:"behavior"`
	Message  string          `json:"message,omitempty"`
	Input    json.RawMessage `json:"updatedInput,omitempty"`
}

const poll = 300 * time.Millisecond

// Hook hands a plan to the block and waits for the answer. It returns without
// one when ctx ends, or when the person answers in the terminal.
func Hook(ctx context.Context, input io.Reader, output io.Writer, block string) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	var call hookInput
	if err := json.NewDecoder(input).Decode(&call); err != nil {
		return fmt.Errorf("read the hook's input: %w", err)
	}
	switch call.Event {
	case "PostToolUse": // The plan was accepted, here or in the terminal.
		return store.turn(call.Session, approved, waiting, closed)
	case "Stop": // Claude is done. A new plan would have changed the state.
		return store.turn(call.Session, replied, revising)
	}
	var tool struct {
		Plan string `json:"plan"`
	}
	if err := json.Unmarshal(call.Input, &tool); err != nil {
		return fmt.Errorf("read the plan: %w", err)
	}
	if strings.TrimSpace(tool.Plan) == "" {
		return nil // There is nothing to review, so leave it to the terminal.
	}
	store.prune()
	plan, err := store.update(call.Session, func(plan *Plan) error {
		if plan.arrivedTwice(tool.Plan) {
			return errTwice
		}
		plan.present(tool.Plan, call.Folder, block, os.Getpid())
		return nil
	})
	if errors.Is(err, errTwice) {
		return nil
	} else if err != nil {
		return err
	}
	answer, err := store.wait(ctx, call.Session, plan.Version)
	if answer == nil || err != nil {
		return err
	}
	reply := decision{Behavior: "deny", Message: answer.Message}
	if answer.Approve {
		// Claude Code ignores an approval of a plan without its input.
		reply = decision{Behavior: "allow", Input: call.Input}
	}
	return json.NewEncoder(output).Encode(map[string]any{
		"hookSpecificOutput": map[string]any{"hookEventName": "PermissionRequest", "decision": reply},
	})
}

var errTwice = errors.New("another hook has this plan")

// arrivedTwice says if another hook just brought this plan and still waits. That
// happens when both the claude command and the user's settings have the hook.
func (plan Plan) arrivedTwice(text string) bool {
	return plan.Text == text && plan.Process != os.Getpid() && time.Since(plan.At) < 10*time.Second &&
		plan.current().State == waiting
}

// turn changes the state of a session's plan, if it has one in these states.
func (store store) turn(session, state string, from ...string) error {
	if plan, err := store.read(session); err != nil || !slices.Contains(from, plan.State) {
		return nil // Most sessions have no plan.
	}
	_, err := store.update(session, func(plan *Plan) error {
		if slices.Contains(from, plan.State) {
			plan.State = state
		}
		return nil
	})
	return err
}

// wait returns the answer to this version, or nil if none will come.
func (store store) wait(ctx context.Context, session string, version int) (*Answer, error) {
	for {
		plan, err := store.read(session)
		if err != nil || plan.Version != version || plan.State != waiting {
			return nil, err
		}
		if plan.Answer != nil {
			var answer *Answer
			_, err := store.update(session, func(plan *Plan) error {
				if plan.Version == version && plan.Answer != nil {
					answer = plan.Answer
					plan.take()
				}
				return nil
			})
			// Without an answer, the block took it back meanwhile.
			if answer != nil || err != nil {
				return answer, err
			}
		}
		select {
		case <-ctx.Done():
			_, err := store.update(session, func(plan *Plan) error {
				if plan.Version == version && plan.State == waiting {
					plan.State, plan.Answer = closed, nil
				}
				return nil
			})
			return nil, err
		case <-time.After(poll):
		}
	}
}

// take records that the session has the answer.
func (plan *Plan) take() {
	if plan.Answer.Approve {
		plan.State = approved
	} else {
		plan.State = revising
		for index := range plan.Comments {
			if plan.Comments[index].State == open {
				plan.Comments[index].State = sent
			}
		}
	}
	plan.Answer = nil
}

var errMovedOn = errors.New("Claude no longer waits for this plan. Press t to open its session")

// answer gives the hook an answer and waits until it has it, so that nothing
// shows as sent that Claude did not get.
func (store store) answer(ctx context.Context, session string, version int, approve bool, message string) (Plan, error) {
	plan, err := store.update(session, func(plan *Plan) error {
		if plan.Version != version {
			return errors.New("Claude has changed the plan. Look at the new version first")
		} else if plan.current().State != waiting {
			return errMovedOn
		}
		if approve && plan.unsent() > 0 {
			return errors.New("there are comments that are not sent. Send or resolve them first")
		} else if !approve {
			if plan.unsent() == 0 && message == "" {
				return errors.New("there is nothing to send. Press c to comment")
			}
			message = plan.feedback(message)
		}
		plan.Answer = &Answer{Version: version, Approve: approve, Message: message}
		return nil
	})
	if err != nil {
		return plan, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*poll)
	defer cancel()
	for plan.Answer != nil {
		select {
		case <-ctx.Done():
			taken := false
			plan, err = store.update(session, func(plan *Plan) error {
				taken = plan.Answer == nil
				plan.Answer = nil
				return nil
			})
			if err == nil && !taken {
				err = errMovedOn
			}
			return plan, err
		case <-time.After(poll / 3):
		}
		if plan, err = store.read(session); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// feedback is what Claude reads when the person wants changes.
func (plan Plan) feedback(message string) string {
	var text strings.Builder
	text.WriteString("The user reviewed your plan and wants changes before you start.\n")
	if message != "" {
		fmt.Fprintf(&text, "\n%s\n", message)
	}
	if plan.unsent() > 0 {
		text.WriteString("\nComments on parts of the plan:\n")
	}
	number := 0
	for _, comment := range plan.Comments {
		if comment.State != open {
			continue
		}
		number++
		where := "A part that is no longer in the plan"
		if comment.Line > 0 {
			where = fmt.Sprintf("Line %d", comment.Line)
		}
		fmt.Fprintf(&text, "\n%d. %s:\n   > %s\n   %s\n", number, where,
			strings.ReplaceAll(comment.Source, "\n", "\n   > "), comment.Body)
	}
	text.WriteString("\nAnswer any questions in the plan itself. Revise the plan, then present it again for approval.\n")
	return text.String()
}
