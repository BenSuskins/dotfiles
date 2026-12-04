package links

// Tone describes what a label means. The SDK maps it to the terminal's palette.
type Tone uint8

const (
	ToneNeutral Tone = iota
	ToneInformation
	TonePositive
	ToneCaution
	ToneNegative
)

// Label is a text field with a semantic tone. Its text carries the meaning
// even when the terminal cannot show color.
type Label struct {
	Text string
	Tone Tone
}

func (tone Tone) paint(text string, color bool) string {
	if !color || text == "" {
		return text
	}
	var style string
	switch tone {
	case ToneInformation:
		style = "\x1b[36m"
	case TonePositive:
		style = "\x1b[32m"
	case ToneCaution:
		style = "\x1b[33m"
	case ToneNegative:
		style = "\x1b[31m"
	default:
		return text
	}
	return style + text + "\x1b[39m"
}
