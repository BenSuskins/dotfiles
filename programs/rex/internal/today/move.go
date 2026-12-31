package today

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/linear"
)

// column is a workflow state for the block, as in the data of an item.
type column struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Order   string `json:"order"`
	Current bool   `json:"current"`
	OnBoard bool   `json:"on_board"`
}

func columnOf(state linear.State, current string) column {
	return column{ID: state.ID, Name: state.Name, Order: state.Order(), Current: state.ID == current, OnBoard: onBoard(state)}
}

// onBoard is true for the states whose issues linear.Client.Issues loads.
func onBoard(state linear.State) bool {
	return state.Type == "unstarted" || state.Type == "started" || state.Type == "completed"
}

func states(ctx context.Context, client linear.Client, link string) ([]column, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	states, current, err := client.States(ctx, link)
	if err != nil {
		return nil, err
	}
	columns := []column{}
	for _, state := range states {
		// Linear moves an issue to duplicate only through a link to the other one.
		if state.Type != "duplicate" {
			columns = append(columns, columnOf(state, current))
		}
	}
	return columns, nil
}

// move changes the state to the one with this ID, or by a number of states on
// the board, counted from where the issue is in Linear now.
func move(ctx context.Context, client linear.Client, link, stateID string, step int) (column, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if stateID == "" {
		states, current, err := client.States(ctx, link)
		if err != nil {
			return column{}, err
		}
		if stateID, err = neighbor(states, current, step); err != nil {
			return column{}, err
		}
	}
	state, err := client.Move(ctx, link, stateID)
	if errors.Is(err, linear.ErrForbidden) {
		return column{}, fmt.Errorf("the API key needs write access (%w)", err)
	} else if err != nil {
		return column{}, err
	}
	return columnOf(state, state.ID), nil
}

func neighbor(states []linear.State, current string, step int) (string, error) {
	var ids []string
	at := -1
	for _, state := range states {
		if onBoard(state) {
			if state.ID == current {
				at = len(ids)
			}
			ids = append(ids, state.ID)
		}
	}
	if at < 0 {
		return "", errors.New("the issue has left the board, refresh to see it")
	}
	if at+step < 0 || at+step >= len(ids) || step == 0 {
		return "", errors.New("there is no column on that side")
	}
	return ids[at+step], nil
}
