package pullrequests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BenSuskins/dotfiles/programs/repos/rexplugin"
)

type snapshot struct {
	Scope string
	List  rexplugin.List
}

// NewGitHub uses a private, best-effort snapshot in the user cache directory.
func NewGitHub(timings *slog.Logger) GitHub {
	source := GitHub{timings: timings}
	if directory, err := os.UserCacheDir(); err == nil {
		source.cachePath = filepath.Join(directory, "repos", "pull-requests-v1.json")
	}
	return source
}

func (source GitHub) PrepareList(ctx context.Context) rexplugin.ListRefresh {
	started := time.Now()
	localContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	localToken := authToken(localContext, "--no-refresh")
	scope := credentialScope(localToken)
	saved := source.readSnapshot(scope)
	if saved == nil {
		source.recordTiming("Local snapshot miss", started)
	} else {
		source.recordTiming("Saved rows ready", started)
	}
	return rexplugin.ListRefresh{
		Scope: scope,
		Saved: saved,
		Load: func(ctx context.Context) (rexplugin.List, string, error) {
			return source.refresh(ctx, started, localToken)
		},
	}
}

func (source GitHub) refresh(ctx context.Context, started time.Time, localToken string) (rexplugin.List, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Let gh refresh an expiring credential, then use that same credential for
	// every request so a concurrent gh auth switch cannot mislabel the snapshot.
	request := githubRequest(github)
	token := authToken(ctx)
	if token == "" {
		token = localToken
	}
	scope := credentialScope(token)
	if token != "" {
		request = func(ctx context.Context, arguments ...string) ([]byte, error) {
			return runGitHub(ctx, token, arguments...)
		}
	}
	list, complete, err := source.list(ctx, request)
	if err != nil {
		source.recordTiming("Refresh failed", started)
		return list, scope, err
	}
	if complete {
		list.UpdatedAt = time.Now()
		source.writeSnapshot(scope, list)
		source.recordTiming("Fresh rows ready", started)
	} else {
		source.recordTiming("Partial rows ready", started)
	}
	return list, scope, nil
}

func authToken(ctx context.Context, flags ...string) string {
	arguments := append([]string{"auth", "token", "--hostname", "github.com"}, flags...)
	output, err := github(ctx, arguments...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

func credentialScope(token string) string {
	if token == "" {
		return ""
	}
	digest := sha256.Sum256([]byte("github.com\x00" + token))
	return hex.EncodeToString(digest[:])
}

func (source GitHub) readSnapshot(scope string) *rexplugin.List {
	if source.cachePath == "" || scope == "" {
		return nil
	}
	contents, err := os.ReadFile(source.cachePath)
	if err != nil {
		return nil
	}
	var saved snapshot
	if err := json.Unmarshal(contents, &saved); err != nil || saved.Scope != scope || saved.List.UpdatedAt.IsZero() {
		return nil
	}
	return &saved.List
}

func (source GitHub) writeSnapshot(scope string, list rexplugin.List) {
	if source.cachePath == "" || scope == "" {
		return
	}
	directory := filepath.Dir(source.cachePath)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return
	}
	file, err := os.CreateTemp(directory, ".pull-requests-*")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	encodeError := json.NewEncoder(file).Encode(snapshot{Scope: scope, List: list})
	closeError := file.Close()
	if encodeError == nil && closeError == nil {
		_ = os.Rename(file.Name(), source.cachePath)
	}
}

func (source GitHub) recordTiming(stage string, started time.Time) {
	if source.timings != nil {
		source.timings.Info(stage, "elapsed", time.Since(started))
	}
}
