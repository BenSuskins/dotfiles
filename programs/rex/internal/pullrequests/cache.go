package pullrequests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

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
		source.cache = sdk.Cache{Path: filepath.Join(directory, "repos", name)}
	}
	return source
}

func (source GitHub) PrepareList(ctx context.Context) sdk.ListRefresh {
	localContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	localToken := authToken(localContext, "--no-refresh")
	scope := credentialScope(localToken)
	saved := source.cache.Read(scope)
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
		source.cache.Write(scope, list)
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
