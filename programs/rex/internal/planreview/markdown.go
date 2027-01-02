package planreview

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/clipperhouse/displaywidth"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
)

// Span is a piece of text and its style: strong, emphasis, code, link, struck,
// or a syntax class in a code block.
type Span = pullrequests.Span

// Element is the smallest part of a plan that can get a comment: a heading, a
// paragraph, a list item, a line of code or a table row.
type Element struct {
	Kind    string   `json:"kind"` // heading, text, code, row or rule.
	Line    int      `json:"line"` // The first and last line in the Markdown.
	End     int      `json:"end"`
	Level   int      `json:"level,omitempty"`  // Of a heading.
	Indent  int      `json:"indent,omitempty"` // Of a list item, in levels.
	Marker  string   `json:"marker,omitempty"` // Of a list item. "[ ]" and "[x]" are tasks.
	Quoted  bool     `json:"quoted,omitempty"`
	Gap     bool     `json:"gap,omitempty"` // An empty row comes before it.
	Changed bool     `json:"changed,omitempty"`
	Text    []Span   `json:"text"`
	Number  int      `json:"number,omitempty"` // Of a line of code.
	Label   string   `json:"label,omitempty"`  // The language, on the first line of code.
	Cells   [][]Span `json:"cells,omitempty"`
	Widths  []int    `json:"widths,omitempty"` // The widest cell of each column.
	Head    bool     `json:"head,omitempty"`   // The first row of a table.
}

func (element Element) plain() string {
	var parts []string
	for _, spans := range append([][]Span{element.Text}, element.Cells...) {
		if text := plain(spans); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " | ")
}

func plain(spans []Span) string {
	var text strings.Builder
	for _, span := range spans {
		text.WriteString(span[0])
	}
	return text.String()
}

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

type parser struct {
	source   []byte
	elements []Element
}

// place is where a block is: inside which lists and quotes.
type place struct {
	indent int
	marker string
	quoted bool
	tight  bool
}

// parse splits Markdown into elements, in order.
func parse(source string) []Element {
	parser := parser{source: []byte(source), elements: []Element{}}
	parser.blocks(markdown.Parser().Parse(text.NewReader(parser.source)), &place{})
	return parser.elements
}

func (parser *parser) add(element Element) {
	if element.Text == nil {
		element.Text = []Span{}
	}
	if len(parser.elements) == 0 {
		element.Gap = false
	}
	parser.elements = append(parser.elements, element)
}

func (parser *parser) lineAt(offset int) int {
	return 1 + strings.Count(string(parser.source[:min(offset, len(parser.source))]), "\n")
}

// lines returns the first and last source line of a block. A block that is
// empty is on the line after the one before it.
func (parser *parser) lines(node ast.Node) (int, int) {
	first, last := -1, -1
	_ = ast.Walk(node, func(child ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		note := func(segment text.Segment) {
			if first < 0 || segment.Start < first {
				first = segment.Start
			}
			last = max(last, segment.Stop-1, segment.Start)
		}
		if child.Type() == ast.TypeBlock {
			for index := range child.Lines().Len() {
				note(child.Lines().At(index))
			}
		} else if leaf, ok := child.(*ast.Text); ok {
			note(leaf.Segment)
		}
		return ast.WalkContinue, nil
	})
	if first < 0 {
		next := 1
		if count := len(parser.elements); count > 0 {
			next = parser.elements[count-1].End + 1
		}
		return next, next
	}
	return parser.lineAt(first), parser.lineAt(last)
}

func (parser *parser) blocks(parent ast.Node, at *place) {
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		// The first block of a list item has its marker, and the next ones only
		// its indent.
		marker := at.marker
		at.marker = ""
		first, last := parser.lines(node)
		gap := !at.tight || marker == "" && node.PreviousSibling() == nil
		switch node := node.(type) {
		case *ast.Heading:
			parser.add(Element{
				Kind: "heading", Level: node.Level, Line: first, End: last, Gap: true,
				Indent: at.indent, Marker: marker, Quoted: at.quoted, Text: parser.inline(node),
			})
		case *ast.List:
			number := node.Start
			for item := node.FirstChild(); item != nil; item = item.NextSibling() {
				marker := "•"
				if node.IsOrdered() {
					marker = strconv.Itoa(number) + "."
					number++
				}
				inside := place{indent: at.indent + 1, marker: marker, quoted: at.quoted, tight: node.IsTight}
				before := len(parser.elements)
				parser.blocks(item, &inside)
				if len(parser.elements) == before {
					line, _ := parser.lines(item)
					parser.add(Element{Kind: "text", Line: line, End: line, Indent: inside.indent, Marker: marker, Quoted: at.quoted})
				}
				// A list in a tight list follows its item without an empty row.
				parser.elements[before].Gap = before > 0 && (!node.IsTight || item.PreviousSibling() == nil && !at.tight)
			}
		case *ast.Blockquote:
			parser.blocks(node, &place{indent: at.indent, marker: marker, quoted: true})
		case *ast.FencedCodeBlock:
			language := string(node.Language(parser.source))
			parser.code(node, language, at)
		case *ast.CodeBlock, *ast.HTMLBlock:
			parser.code(node, "", at)
		case *ast.ThematicBreak:
			parser.add(Element{Kind: "rule", Line: first, End: last, Gap: true})
		case *extast.Table:
			parser.table(node, at)
		default:
			spans := parser.inline(node)
			if task := node.FirstChild(); task != nil {
				if box, ok := task.(*extast.TaskCheckBox); ok {
					marker = map[bool]string{true: "[x]", false: "[ ]"}[box.IsChecked]
					if len(spans) > 0 {
						spans[0][0] = strings.TrimLeft(spans[0][0], " ")
					}
				}
			}
			parser.add(Element{
				Kind: "text", Line: first, End: last, Gap: gap && !(at.tight && marker != ""),
				Indent: at.indent, Marker: marker, Quoted: at.quoted, Text: spans,
			})
		}
	}
}

func (parser *parser) code(node ast.Node, language string, at *place) {
	var code strings.Builder
	first, _ := parser.lines(node)
	for index := range node.Lines().Len() {
		segment := node.Lines().At(index)
		code.Write(segment.Value(parser.source))
	}
	for index, line := range pullrequests.Highlight(language, code.String()) {
		element := Element{
			Kind: "code", Line: first + index, End: first + index, Gap: index == 0,
			Indent: at.indent, Quoted: at.quoted, Text: line, Number: index + 1,
		}
		if index == 0 {
			element.Label = language
		}
		parser.add(element)
	}
}

func (parser *parser) table(table *extast.Table, at *place) {
	start := len(parser.elements)
	var widths []int
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		line, _ := parser.lines(row)
		_, head := row.(*extast.TableHeader)
		element := Element{Kind: "row", Line: line, End: line, Gap: head, Head: head, Indent: at.indent, Quoted: at.quoted}
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			spans := parser.inline(cell)
			column := len(element.Cells)
			if column == len(widths) {
				widths = append(widths, 1)
			}
			widths[column] = max(widths[column], displaywidth.String(plain(spans)))
			element.Cells = append(element.Cells, spans)
		}
		parser.add(element)
	}
	for index := start; index < len(parser.elements); index++ {
		parser.elements[index].Widths = widths
	}
}

// inline returns the text of a block, where a line break is a space.
func (parser *parser) inline(block ast.Node) []Span {
	spans := []Span{}
	add := func(text, style string) {
		text = strings.Map(func(character rune) rune {
			if unicode.IsControl(character) {
				return -1
			}
			return character
		}, strings.NewReplacer("\n", " ", "\t", " ").Replace(strings.ToValidUTF8(text, "�")))
		if last := len(spans) - 1; last >= 0 && spans[last][1] == style {
			spans[last][0] += text
		} else if text != "" {
			spans = append(spans, Span{text, style})
		}
	}
	var walk func(ast.Node, string)
	walk = func(parent ast.Node, style string) {
		for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
			switch node := node.(type) {
			case *ast.Text:
				value := node.Segment.Value(parser.source)
				if style != "code" {
					value = util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(value)))
				}
				add(string(value), style)
				if node.SoftLineBreak() || node.HardLineBreak() {
					add(" ", style)
				}
			case *ast.String:
				add(string(node.Value), style)
			case *ast.CodeSpan:
				walk(node, "code")
			case *ast.Emphasis:
				walk(node, map[bool]string{true: "strong", false: "emphasis"}[node.Level > 1])
			case *extast.Strikethrough:
				walk(node, "struck")
			case *ast.Link:
				walk(node, "link")
			case *ast.AutoLink:
				add(string(node.Label(parser.source)), "link")
			case *ast.RawHTML:
				for index := range node.Segments.Len() {
					segment := node.Segments.At(index)
					add(string(segment.Value(parser.source)), style)
				}
			default:
				walk(node, style)
			}
		}
	}
	walk(block, "")
	return spans
}
