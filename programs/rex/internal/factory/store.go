package factory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

var ErrRunNotFound = errors.New("factory run not found")

type Store struct {
	database *sql.DB
}

func OpenStore(ctx context.Context, path string) (*Store, error) {
	database, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open factory database: %w", err)
	}
	database.SetMaxOpenConns(1)
	_, err = database.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS factory_runs (
		id TEXT PRIMARY KEY,
		state BLOB NOT NULL
	)`)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("initialize factory database: %w", err), database.Close())
	}
	return &Store{database: database}, nil
}

func (store *Store) Close() error {
	return store.database.Close()
}

func (store *Store) Create(ctx context.Context, run Run) (Run, error) {
	run.Updated = time.Now().UTC()
	state, err := json.Marshal(run)
	if err != nil {
		return Run{}, err
	}
	_, err = store.database.ExecContext(ctx, `INSERT INTO factory_runs (id, state) VALUES (?, ?)`, run.ID, state)
	return run, err
}

func (store *Store) Get(ctx context.Context, id string) (Run, error) {
	return readRun(store.database.QueryRowContext(ctx, `SELECT state FROM factory_runs WHERE id = ?`, id))
}

func (store *Store) List(ctx context.Context) ([]Run, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT state FROM factory_runs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]Run, 0)
	for rows.Next() {
		run, err := readRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (store *Store) Update(ctx context.Context, id string, change func(*Run) error) (Run, error) {
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	defer transaction.Rollback()
	run, err := readRun(transaction.QueryRowContext(ctx, `SELECT state FROM factory_runs WHERE id = ?`, id))
	if err != nil {
		return Run{}, err
	}
	if err := change(&run); err != nil {
		return Run{}, err
	}
	run.Updated = time.Now().UTC()
	state, err := json.Marshal(run)
	if err != nil {
		return Run{}, err
	}
	if _, err := transaction.ExecContext(ctx, `UPDATE factory_runs SET state = ? WHERE id = ?`, state, id); err != nil {
		return Run{}, err
	}
	if err := transaction.Commit(); err != nil {
		return Run{}, err
	}
	return run, nil
}

type rowScanner interface {
	Scan(...any) error
}

func readRun(row rowScanner) (Run, error) {
	var state []byte
	if err := row.Scan(&state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Run{}, ErrRunNotFound
		}
		return Run{}, err
	}
	var run Run
	if err := json.Unmarshal(state, &run); err != nil {
		return Run{}, fmt.Errorf("decode factory run: %w", err)
	}
	return run, nil
}
