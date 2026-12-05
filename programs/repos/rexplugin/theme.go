package rexplugin

import "strings"

// The palette uses 256-color SGR codes so Bubble Tea can adapt them to
// the host terminal's color capabilities and honor NO_COLOR.
const (
	primary  = "38;5;255"
	emphasis = "1;" + primary
	muted    = "38;5;248"
	rule     = "38;5;240"
	accent   = "38;5;81"
	success  = "38;5;120"
	warning  = "38;5;222"
	failure  = "38;5;210"
)

// Group accents distinguish adjacent rows and detail sections. Status colors
// keep their semantic meaning regardless of the group accent.
func groupAccent(index int) string {
	colors := [...]string{accent, "38;5;183", "38;5;80", "38;5;211", "38;5;215"}
	return colors[index%len(colors)]
}

func indicatorStyle(tone Tone) (icon, style string) {
	switch tone {
	case Positive:
		return "✓", success
	case Warning:
		return "◷", warning
	case Negative:
		return "×", failure
	case Informational:
		return "◌", accent
	default:
		return "·", muted
	}
}

func indicatorText(badge Badge) (text, style string) {
	label := strings.TrimSpace(singleLine(badge.Label))
	if label == "" {
		return "", ""
	}
	icon, style := indicatorStyle(badge.Tone)
	return icon + " " + label, style
}
