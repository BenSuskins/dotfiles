package pullrequests

import (
	"strings"
	"testing"

	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

func TestDescribePull(t *testing.T) {
	about := pullFacts{Title: "Retry\nfailed uploads", Head: "retry", Base: "main"}
	about.Author.Login = "sam"
	sections := []sdk.Section{
		{Title: "Changed files", Text: "api/upload.go"},
		{Title: "Checks", Entries: []sdk.DetailEntry{{Text: "lint", Badge: sdk.Badge{Label: "Failed"}}}},
		{Title: "Discussion", Text: strings.Repeat("é", contextLimit)},
	}
	link := "https://github.com/acme/shop/pull/42"
	agent := describePull(link, "shop #42", about, sections, false)
	if agent.Name != "shop #42 Retry failed uploads" {
		t.Errorf("name = %q", agent.Name)
	}
	for _, want := range []string{link, "sam wrote it", "api/upload.go", "Failed lint", "gh pr checkout 42", "until I ask", "The rest is left out"} {
		if !strings.Contains(agent.Brief, want) {
			t.Errorf("the brief misses %q", want)
		}
	}
	if len(agent.Brief) > contextLimit+2000 || strings.ToValidUTF8(agent.Brief, "") != agent.Brief {
		t.Errorf("the brief has %d bytes, or a broken character", len(agent.Brief))
	}
	coordinator := describePull(link, "shop #42", about, sections, true)
	if !strings.Contains(coordinator.Brief, `name with "shop #42"`) || strings.Contains(coordinator.Brief, "gh pr checkout") {
		t.Errorf("coordinator brief = %.1200s", coordinator.Brief)
	}
}
