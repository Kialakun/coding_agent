package main

import "testing"

func TestHasActionableComment(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    bool
	}{
		{name: "line marker", content: "const x = 1; // TODO implement this", want: true},
		{name: "html marker", content: "<!-- GENERATE dashboard -->", want: true},
		{name: "block marker", content: "/* FIX this bug */", want: true},
		{name: "sentence case", content: "// Todo: implement this", want: false},
		{name: "marker in string", content: `const example = "// TODO implement this";`, want: false},
		{name: "marker in ordinary prose", content: "// This needs a fix eventually", want: false},
		{name: "marker within a larger word", content: "// TODOable is not a marker", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasActionableComment(tt.content); got != tt.want {
				t.Fatalf("hasActionableComment() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExtractActionableComments(t *testing.T) {
	content := `// GENERATE: a dashboard for monitoring downtime
const example = "// FIX: this is only a string";
/* DEBUG: log the current state */
<!-- TODO: add accessible labels -->`
	got := extractActionableComments(content)
	if len(got) != 3 {
		t.Fatalf("got %d actionable comments, want 3: %#v", len(got), got)
	}
	if got[0] != "// GENERATE: a dashboard for monitoring downtime" {
		t.Errorf("first directive = %q", got[0])
	}
	if got[1] != "/* DEBUG: log the current state */" {
		t.Errorf("second directive = %q", got[1])
	}
	if got[2] != "<!-- TODO: add accessible labels -->" {
		t.Errorf("third directive = %q", got[2])
	}
}
