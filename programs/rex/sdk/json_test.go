package sdk_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

type jsonSource struct{ err error }

func (source jsonSource) List(context.Context) (sdk.List, error) { return sdk.List{}, source.err }

func (source jsonSource) PrepareList(context.Context) sdk.ListRefresh {
	return sdk.ListRefresh{Load: func(context.Context) (sdk.List, string, error) {
		return sdk.List{Items: []sdk.Item{{
			Title: "Fix retry", URL: "https://github.com/team/service/pull/42",
			Statuses: []sdk.Badge{{Label: "CI passed", Tone: sdk.Positive}},
			Badge:    sdk.Badge{Label: "Draft"},
		}}}, "", source.err
	}}
}

func (source jsonSource) Details(context.Context, sdk.Item) ([]sdk.Section, error) {
	return []sdk.Section{{Title: "Overview", Layout: sdk.Overview, Entries: []sdk.DetailEntry{
		{Text: "Improve **retry**", Format: sdk.Markdown},
	}}}, source.err
}

func TestWriteJSON(t *testing.T) {
	tests := []struct {
		kind, url, want string
	}{
		{"saved", "", `"items":[]`},
		{"list", "", `"badges":[{"label":"CI passed","tone":"positive"},{"label":"Draft","tone":"neutral"}]`},
		{"details", "https://github.com/team/service/pull/42", `[{"title":"Overview","layout":"overview","entries":[{"text":"Improve retry"}]}]`},
	}
	for _, test := range tests {
		var output bytes.Buffer
		if err := sdk.WriteJSON(t.Context(), &output, jsonSource{}, test.kind, test.url); err != nil {
			t.Fatal(err)
		}
		if !json.Valid(output.Bytes()) || !strings.Contains(output.String(), test.want) {
			t.Errorf("%s output = %s, want %s", test.kind, output.String(), test.want)
		}
	}
	for _, kind := range []string{"details", "other", "list"} {
		var output bytes.Buffer
		if err := sdk.WriteJSON(t.Context(), &output, jsonSource{err: errors.New("offline")}, kind, ""); err == nil || output.Len() > 0 {
			t.Errorf("%s should fail without output, got %q, %v", kind, output.String(), err)
		}
	}
}
