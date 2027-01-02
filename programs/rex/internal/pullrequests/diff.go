package pullrequests

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// Line is one row of a diff or of a whole file.
type Line struct {
	Kind string `json:"kind"` // "@" starts a hunk, then "+", "-" or " ".
	Old  int    `json:"old,omitempty"`
	New  int    `json:"new,omitempty"`
	Text []Span `json:"text"`
}

// Span is a piece of text and its syntax class, which may be empty. The class
// ends with "!" where an edited line differs from the line that it replaces.
type Span [2]string

func (line Line) plain() string {
	var text strings.Builder
	for _, span := range line.Text {
		text.WriteString(span[0])
	}
	return text.String()
}

// highlightLimit keeps very large files quick to load. They stay unstyled.
const highlightLimit = 5000

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$`)

func parsePatch(name, patch string) []Line {
	lines := []Line{}
	if patch == "" {
		return lines
	}
	rows := strings.Split(patch, "\n")
	var lexer chroma.Lexer
	if len(rows) <= highlightLimit {
		lexer = lexerFor(name)
	}
	var old, new, start int
	for _, row := range rows {
		if header := hunkHeader.FindStringSubmatch(row); header != nil {
			highlightHunk(lexer, lines[start:])
			old, _ = strconv.Atoi(header[1])
			new, _ = strconv.Atoi(header[2])
			lines = append(lines, Line{Kind: "@", Old: old, New: new, Text: plainSpans(header[3])})
			start = len(lines)
			continue
		}
		if row == "" || len(lines) == 0 {
			continue
		}
		line := Line{Kind: row[:1], Text: plainSpans(row[1:])}
		switch line.Kind {
		case "+":
			line.New = new
			new++
		case "-":
			line.Old = old
			old++
		case " ":
			line.Old, line.New = old, new
			old++
			new++
		default: // "\ No newline at end of file"
			continue
		}
		lines = append(lines, line)
	}
	highlightHunk(lexer, lines[start:])
	markEdits(lines)
	return lines
}

// markEdits compares each removed line with the added line that replaces it.
func markEdits(lines []Line) {
	for index := 0; index < len(lines); {
		removed := index
		for index < len(lines) && lines[index].Kind == "-" {
			index++
		}
		added := index
		for index < len(lines) && lines[index].Kind == "+" {
			index++
		}
		if added > removed {
			for offset := 0; removed+offset < added && added+offset < index; offset++ {
				markEdit(&lines[removed+offset], &lines[added+offset])
			}
		}
		if index == removed {
			index++
		}
	}
}

func markEdit(old, new *Line) {
	before, after := []rune(old.plain()), []rune(new.plain())
	shorter := min(len(before), len(after))
	prefix := 0
	for prefix < shorter && before[prefix] == after[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < shorter-prefix && before[len(before)-1-suffix] == after[len(after)-1-suffix] {
		suffix++
	}
	// Marking part of a word is hard to read, so grow to whole words.
	for prefix > 0 && isWord(before[prefix-1]) {
		prefix--
	}
	for suffix > 0 && isWord(before[len(before)-suffix]) {
		suffix--
	}
	// Two lines with little in common are not an edit of each other.
	common := len([]rune(strings.TrimSpace(string(before[:prefix])))) + suffix
	if common*3 < max(len(before), len(after)) {
		return
	}
	old.mark(prefix, len(before)-suffix)
	new.mark(prefix, len(after)-suffix)
}

func isWord(character rune) bool {
	return character == '_' || unicode.IsLetter(character) || unicode.IsDigit(character)
}

func (line *Line) mark(from, to int) {
	if from >= to {
		return
	}
	marked := []Span{}
	position := 0
	for _, span := range line.Text {
		text := []rune(span[0])
		start := min(max(from-position, 0), len(text))
		end := min(max(to-position, start), len(text))
		for _, part := range []Span{
			{string(text[:start]), span[1]}, {string(text[start:end]), span[1] + "!"}, {string(text[end:]), span[1]},
		} {
			if part[0] != "" {
				marked = append(marked, part)
			}
		}
		position += len(text)
	}
	line.Text = marked
}

func wholeFile(name, content string) []Line {
	rows := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	lines := make([]Line, len(rows))
	for index, row := range rows {
		lines[index] = Line{Kind: " ", New: index + 1, Text: plainSpans(row)}
	}
	if len(rows) <= highlightLimit {
		highlightHunk(lexerFor(name), lines)
	}
	return lines
}

// Highlight styles code in a language, such as "go" or "typescript". It returns
// one line for each line of the code.
func Highlight(language, code string) [][]Span {
	rows := strings.Split(strings.TrimSuffix(code, "\n"), "\n")
	lines, styled := make([]Line, len(rows)), make([][]Span, len(rows))
	for index, row := range rows {
		lines[index] = Line{Kind: " ", Text: plainSpans(row)}
	}
	if lexer := lexers.Get(language); lexer != nil && language != "" && len(rows) <= highlightLimit {
		highlightHunk(chroma.Coalesce(lexer), lines)
	}
	for index, line := range lines {
		styled[index] = line.Text
	}
	return styled
}

func lexerFor(name string) chroma.Lexer {
	lexer := lexers.Match(name)
	if lexer == nil {
		return nil
	}
	return chroma.Coalesce(lexer)
}

// highlightHunk styles the old and the new side on their own, because the two
// together are not valid code.
func highlightHunk(lexer chroma.Lexer, lines []Line) {
	if lexer == nil {
		return
	}
	for _, skip := range []string{"+", "-"} {
		var side []int
		var code strings.Builder
		for index, line := range lines {
			if line.Kind != skip {
				side = append(side, index)
				code.WriteString(line.plain() + "\n")
			}
		}
		tokens, err := lexer.Tokenise(nil, code.String())
		if err != nil {
			continue
		}
		for position, row := range chroma.SplitTokensIntoLines(tokens.Tokens()) {
			if position >= len(side) {
				break
			}
			spans := []Span{}
			for _, token := range row {
				text, style := strings.TrimRight(token.Value, "\n"), class(token.Type)
				if last := len(spans) - 1; last >= 0 && spans[last][1] == style {
					spans[last][0] += text
				} else if text != "" {
					spans = append(spans, Span{text, style})
				}
			}
			line := &lines[side[position]]
			// Some lexers change the text. Never show anything but the real line.
			if styled := (Line{Text: spans}); styled.plain() == line.plain() {
				line.Text = spans
			}
		}
	}
}

func class(token chroma.TokenType) string {
	switch {
	case token.InCategory(chroma.Comment):
		return "comment"
	case token.InCategory(chroma.Keyword):
		return "keyword"
	case token.InSubCategory(chroma.LiteralString):
		return "string"
	case token.InCategory(chroma.Literal):
		return "number"
	case token == chroma.NameFunction, token == chroma.NameClass, token == chroma.NameTag, token == chroma.NameAttribute:
		return "name"
	default:
		return ""
	}
}

// plainSpans removes control characters, because a diff can hold anything.
func plainSpans(text string) []Span {
	text = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) && character != '\t' {
			return -1
		}
		return character
	}, strings.ToValidUTF8(text, "�"))
	text = strings.ReplaceAll(text, "\t", "    ")
	if text == "" {
		return []Span{}
	}
	return []Span{{text, ""}}
}
