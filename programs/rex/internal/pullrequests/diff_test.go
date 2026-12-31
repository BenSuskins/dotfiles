package pullrequests

import (
	"strings"
	"testing"
)

func TestParsePatchNumbersBothSides(t *testing.T) {
	patch := "@@ -10,3 +10,4 @@ func retry() {\n \tcount := 1\n-\treturn count\n+\tcount++ // again\n+\treturn count\n }\n\\ No newline at end of file\n@@ -40 +41 @@\n-old\n+new\x1b[31m"
	lines := parsePatch("server.go", patch)
	want := []struct {
		kind     string
		old, new int
		text     string
	}{
		{"@", 10, 10, "func retry() {"},
		{" ", 10, 10, "    count := 1"},
		{"-", 11, 0, "    return count"},
		{"+", 0, 11, "    count++ // again"},
		{"+", 0, 12, "    return count"},
		{" ", 12, 13, "}"},
		{"@", 40, 41, ""},
		{"-", 40, 0, "old"},
		{"+", 0, 41, "new[31m"},
	}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(lines), len(want), lines)
	}
	for index, expected := range want {
		line := lines[index]
		if line.Kind != expected.kind || line.Old != expected.old || line.New != expected.new || line.plain() != expected.text {
			t.Errorf("line %d = %+v, want %+v", index, line, expected)
		}
	}
	if spans := lines[3].Text; spans[len(spans)-1] != (Span{"// again", "comment"}) {
		t.Errorf("comment is not highlighted: %q", spans)
	}
	if lines := parsePatch("image.png", ""); lines == nil || len(lines) != 0 {
		t.Errorf("no patch should give an empty list, got %#v", lines)
	}
}

func TestWholeFileKeepsEveryLine(t *testing.T) {
	content := "package main\n\n/* one\ntwo */\nfunc main() {}\n"
	lines := wholeFile("main.go", content)
	var text []string
	for _, line := range lines {
		text = append(text, line.plain())
	}
	if strings.Join(text, "\n")+"\n" != content || lines[4].New != 5 {
		t.Fatalf("unexpected lines: %+v", lines)
	}
	if lines[3].Text[0] != (Span{"two */", "comment"}) {
		t.Errorf("a comment over two lines lost its style: %q", lines[3].Text)
	}
}

func TestProgressFollowsLinesAfterPush(t *testing.T) {
	lines := parsePatch("a.txt", "@@ -1,2 +1,4 @@\n+added\n same\n+twice\n+twice")
	progress := Progress{Comments: []Comment{
		{Path: "a.txt", Line: 1, Side: "RIGHT", Code: "same", Body: "moved"},
		{Path: "a.txt", Line: 4, Side: "RIGHT", Code: "twice", Body: "stays"},
		{Path: "a.txt", Line: 9, Side: "RIGHT", Code: "twice", Body: "ambiguous"},
		{Path: "gone.txt", Line: 1, Side: "RIGHT", Code: "same", Body: "gone"},
	}}
	moved := progress.moveTo([]ReviewFile{{Path: "a.txt", Lines: lines}})
	for index, want := range []int{2, 4, 0, 0} {
		if moved.Comments[index].Line != want {
			t.Errorf("%s is on line %d, want %d", moved.Comments[index].Body, moved.Comments[index].Line, want)
		}
	}
}

func TestParsePatchMarksEditedWords(t *testing.T) {
	patch := "@@ -1,3 +1,4 @@\n-timeout: 30s # slow\n-gone\n+timeout: 45s # slow\n+something else entirely\n+extra\n same"
	var marked []string
	for _, line := range parsePatch("notes.txt", patch) {
		for _, span := range line.Text {
			if strings.HasSuffix(span[1], "!") {
				marked = append(marked, line.Kind+span[0])
			}
		}
	}
	if strings.Join(marked, " ") != "-30s +45s" {
		t.Errorf("marked %q", marked)
	}
}
