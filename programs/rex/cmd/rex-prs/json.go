package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

// The JSON types are the contract with the Lua block in ../../blocks.

type badgeJSON struct {
	Label string `json:"label"`
	Tone  string `json:"tone"`
}

type itemJSON struct {
	Title    string      `json:"title"`
	Subtitle string      `json:"subtitle"`
	URL      string      `json:"url"`
	Badges   []badgeJSON `json:"badges"`
}

type listJSON struct {
	Items     []itemJSON `json:"items"`
	Summary   string     `json:"summary"`
	Notice    string     `json:"notice"`
	UpdatedAt string     `json:"updated_at"` // Local time, empty when unknown.
}

type entryJSON struct {
	Text  string     `json:"text"`
	Badge *badgeJSON `json:"badge,omitempty"`
}

type sectionJSON struct {
	Title   string      `json:"title"`
	Entries []entryJSON `json:"entries"`
}

// writeJSON prints one result for a Rex block and exits, unlike the dashboard.
func writeJSON(ctx context.Context, output io.Writer, source sdk.CachedSource, request jsonRequest) error {
	var result any
	switch request.kind {
	case "saved":
		saved := source.PrepareList(ctx).Saved
		if saved == nil {
			saved = &sdk.List{}
		}
		result = encodeList(*saved)
	case "list":
		list, _, err := source.PrepareList(ctx).Load(ctx)
		if err != nil {
			return err
		}
		result = encodeList(list)
	case "details":
		if request.url == "" {
			return errors.New("--json=details needs --url")
		}
		sections, err := source.Details(ctx, sdk.Item{URL: request.url})
		if err != nil {
			return err
		}
		result = encodeSections(sections)
	default:
		return fmt.Errorf("unknown JSON output %q; want saved, list or details", request.kind)
	}
	return json.NewEncoder(output).Encode(result)
}

func encodeList(list sdk.List) listJSON {
	encoded := listJSON{Items: []itemJSON{}, Summary: list.Summary, Notice: list.Notice}
	if !list.UpdatedAt.IsZero() {
		encoded.UpdatedAt = list.UpdatedAt.Local().Format(time.DateTime)
	}
	for _, item := range list.Items {
		badges := []badgeJSON{}
		for _, badge := range append(append([]sdk.Badge(nil), item.Statuses...), item.Badge) {
			if badge.Label != "" {
				badges = append(badges, encodeBadge(badge))
			}
		}
		encoded.Items = append(encoded.Items, itemJSON{Title: item.Title, Subtitle: item.Subtitle, URL: item.URL, Badges: badges})
	}
	return encoded
}

func encodeSections(sections []sdk.Section) []sectionJSON {
	encoded := []sectionJSON{}
	for _, section := range sections {
		entries := []entryJSON{}
		if section.Text != "" {
			entries = append(entries, entryJSON{Text: plainText(section.Text, section.Format)})
		}
		for _, entry := range section.Entries {
			item := entryJSON{Text: plainText(entry.Text, entry.Format)}
			if entry.Badge.Label != "" {
				badge := encodeBadge(entry.Badge)
				item.Badge = &badge
			}
			entries = append(entries, item)
		}
		encoded = append(encoded, sectionJSON{Title: section.Title, Entries: entries})
	}
	return encoded
}

func plainText(text string, format sdk.ContentFormat) string {
	if format == sdk.Markdown {
		return sdk.PlainMarkdown(text)
	}
	return text
}

func encodeBadge(badge sdk.Badge) badgeJSON {
	tone := "neutral"
	switch badge.Tone {
	case sdk.Positive:
		tone = "positive"
	case sdk.Warning:
		tone = "warning"
	case sdk.Negative:
		tone = "negative"
	case sdk.Informational:
		tone = "info"
	}
	return badgeJSON{Label: badge.Label, Tone: tone}
}
