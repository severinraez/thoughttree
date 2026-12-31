package chapter

import "testing"

func TestSections(t *testing.T) {
	const content = "Intro.\n\n# One\na\n\n## `One` *b*\nb\n\n```\n# no heading\n```\n\nTwo\n===\nc\n### Deep\nd\n## Up\ne"
	want := map[string]string{
		"One":   "# One\na\n\n## `One` *b*\nb\n\n```\n# no heading\n```\n\n",
		"One b": "## `One` *b*\nb\n\n```\n# no heading\n```\n\n",
		"Two":   "Two\n===\nc\n### Deep\nd\n## Up\ne",
		"Deep":  "### Deep\nd\n",
		"Up":    "## Up\ne",
	}
	got := Sections(content)
	if len(got) != len(want) {
		t.Errorf("%d sections: %+v", len(got), got)
	}
	for _, s := range got {
		if text := content[s.Start:s.End]; text != want[s.Heading] {
			t.Errorf("%s = %q, want %q", s.Heading, text, want[s.Heading])
		}
		if h := At(got, s.Start); h != s.Heading {
			t.Errorf("At the start of %s: %q", s.Heading, h)
		}
	}
	if h := At(got, 0); h != "" {
		t.Errorf("At(0) = %q", h)
	}
	if s := Sections("no headings"); s != nil {
		t.Errorf("without headings: %+v", s)
	}
}
