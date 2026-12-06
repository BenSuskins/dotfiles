package sdk

import "strings"

// RGB accents keep the palette consistent across terminal themes. Bubble Tea
// adapts them to the host terminal's color capabilities.
const (
	primary  = "38;5;255"
	emphasis = "1;" + primary
	muted    = "38;5;248"
	rule     = "38;5;240"
	accent   = "38;2;0;229;255"
	success  = "38;2;100;255;53"
	warning  = "38;2;255;230;0"
	failure  = "38;2;255;71;126"
)

// Group accents distinguish adjacent rows and detail sections. Status colors
// keep their semantic meaning regardless of the group accent.
func groupAccent(index int) string {
	colors := [...]string{
		accent,
		"38;2;185;135;255",
		"38;2;36;245;191",
		"38;2;255;77;216",
		"38;2;255;153;51",
	}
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
