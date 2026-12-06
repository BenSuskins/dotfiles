package pullrequests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

type snapshot struct {
	Scope string
	List  sdk.List
}

// NewGitHub uses a private, best-effort snapshot in the user cache directory.
func NewGitHub(view View) GitHub {
	source := GitHub{view: view}
	if directory, err := os.UserCacheDir(); err == nil {
		var name string
		switch view {
		case ViewMyPullRequests:
			name = "pull-requests-v1.json"
		case ViewReviewRequests:
			name = "pull-requests-review-requests-v1.json"
		default:
			return source
		}
		source.cachePath = filepath.Join(directory, "repos", name)
	}
	return source
}

func (source GitHub) PrepareList(ctx context.Context) sdk.ListRefresh {
	localContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	localToken := authToken(localContext, "--no-refresh")
	scope := credentialScope(localToken)
	saved := source.readSnapshot(scope)
	return sdk.ListRefresh{
		Scope: scope,
		Saved: saved,
		Load: func(ctx context.Context) (sdk.List, string, error) {
			return source.refresh(ctx, localToken)
		},
	}
}

func (source GitHub) refresh(ctx context.Context, localToken string) (sdk.List, string, error) {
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
	list, complete, err := listPullRequests(ctx, request, source.view)
	if err != nil {
		return list, scope, err
	}
	if complete {
		list.UpdatedAt = time.Now()
		source.writeSnapshot(scope, list)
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

func (source GitHub) readSnapshot(scope string) *sdk.List {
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

func (source GitHub) writeSnapshot(scope string, list sdk.List) {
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
