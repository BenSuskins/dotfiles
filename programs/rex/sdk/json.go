package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

// The JSON types are the contract with ../blocks/rex_kit.lua.

type badgeJSON struct {
	Label string `json:"label"`
	Tone  string `json:"tone"`
}

type itemJSON struct {
	Title    string            `json:"title"`
	Subtitle string            `json:"subtitle"`
	URL      string            `json:"url"`
	Badges   []badgeJSON       `json:"badges"`
	Data     map[string]string `json:"data,omitempty"`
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
	Layout  Layout      `json:"layout"`
	Entries []entryJSON `json:"entries"`
}

// WriteJSON prints one result for a Rex block. The kinds are:
//
//   - saved: the list from the last run, which is empty if there is none
//   - list: the live list
//   - details: the sections of the item with this URL
func WriteJSON(ctx context.Context, output io.Writer, source CachedSource, kind, url string) error {
	var result any
	switch kind {
	case "saved":
		saved := source.PrepareList(ctx).Saved
		if saved == nil {
			saved = &List{}
		}
		result = encodeList(*saved)
	case "list":
		list, _, err := source.PrepareList(ctx).Load(ctx)
		if err != nil {
			return err
		}
		result = encodeList(list)
	case "details":
		if url == "" {
			return errors.New("--json=details needs --url")
		}
		sections, err := source.Details(ctx, Item{URL: url})
		if err != nil {
			return err
		}
		result = encodeSections(sections)
	default:
		return fmt.Errorf("unknown JSON output %q; want saved, list or details", kind)
	}
	return json.NewEncoder(output).Encode(result)
}

func encodeList(list List) listJSON {
	encoded := listJSON{Items: []itemJSON{}, Summary: list.Summary, Notice: list.Notice}
	if !list.UpdatedAt.IsZero() {
		encoded.UpdatedAt = list.UpdatedAt.Local().Format(time.DateTime)
	}
	for _, item := range list.Items {
		badges := []badgeJSON{}
		for _, badge := range append(append([]Badge(nil), item.Statuses...), item.Badge) {
			if badge.Label != "" {
				badges = append(badges, encodeBadge(badge))
			}
		}
		encoded.Items = append(encoded.Items, itemJSON{Title: item.Title, Subtitle: item.Subtitle, URL: item.URL, Badges: badges, Data: item.Data})
	}
	return encoded
}

func encodeSections(sections []Section) []sectionJSON {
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
		encoded = append(encoded, sectionJSON{Title: section.Title, Layout: section.Layout, Entries: entries})
	}
	return encoded
}

func plainText(text string, format ContentFormat) string {
	if format == Markdown {
		return PlainMarkdown(text)
	}
	return text
}

func encodeBadge(badge Badge) badgeJSON {
	return badgeJSON{Label: badge.Label, Tone: badge.Tone.String()}
}

// String returns the name that blocks use for the tone.
func (tone Tone) String() string {
	switch tone {
	case Positive:
		return "positive"
	case Warning:
		return "warning"
	case Negative:
		return "negative"
	case Informational:
		return "info"
	}
	return "neutral"
}
