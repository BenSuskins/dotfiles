package sdk

import (
	"strings"
	"unicode"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

func renderMarkdown(content string, width int) ([]string, error) {
	style := styles.DarkStyleConfig
	zeroMargin := uint(0)
	style.Document.Margin = &zeroMargin
	style.H1.Prefix, style.H1.Suffix, style.H1.BackgroundColor = "", "", nil
	style.H2.Prefix, style.H2.Suffix = "", ""
	style.H3.Prefix, style.H3.Suffix = "", ""
	style.H4.Prefix, style.H4.Suffix = "", ""
	style.H5.Prefix, style.H5.Suffix = "", ""
	style.H6.Prefix, style.H6.Suffix = "", ""
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStyles(style),
		glamour.WithWordWrap(max(1, width)),
	)
	if err != nil {
		return nil, err
	}

	content = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) && character != '\n' {
			return -1
		}
		return character
	}, content)
	rendered, err := renderer.Render(content)
	if err != nil {
		return nil, err
	}
	rendered = strings.TrimRight(rendered, "\n")
	if rendered == "" {
		return nil, nil
	}

	lines := strings.Split(rendered, "\n")
	for index := range lines {
		lines[index] = strings.TrimRight(lines[index], " ")
	}
	return lines, nil
}

// PlainMarkdown renders Markdown as unstyled text for hosts that draw their own
// interface. Paragraphs stay on one line so the host can wrap them.
func PlainMarkdown(content string) string {
	lines, err := renderMarkdown(content, 4096)
	if err != nil {
		return content
	}
	for index, line := range lines {
		lines[index] = strings.TrimRight(ansi.Strip(line), " ")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}
