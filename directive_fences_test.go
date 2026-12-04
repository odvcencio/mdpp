package mdpp

import (
	"strings"
	"testing"
)

func TestDirectiveNestingTracksEachFenceLength(t *testing.T) {
	source := "::::outer\n:::inner\n::::\n# Inner\n::: \t\n# Outer\n::::\n\n# After\n"
	doc := MustParse([]byte(source))
	if !doc.StructureCertified() {
		t.Fatalf("parse diagnostics: %+v", doc.Diagnostics())
	}
	directives := doc.Root.Find(NodeContainerDirective)
	if len(directives) != 2 || directives[0].Attr("name") != "outer" || directives[1].Attr("name") != "inner" {
		t.Fatalf("unexpected directives:\n%s", DumpTreeForSnapshot(doc.Root))
	}
	if child := directives[1].Find(NodeHeading); len(child) != 1 || collectNodeText(child[0]) != "Inner" {
		t.Fatalf("mismatched closer changed the inner directive:\n%s", DumpTreeForSnapshot(doc.Root))
	}
	if directives[0].Range.EndByte > strings.Index(source, "# After") {
		t.Fatalf("closing fence swallowed the following heading:\n%s", DumpTreeForSnapshot(doc.Root))
	}
}

func TestDirectiveFencesIgnoreShorterAndDifferentCodeDelimiters(t *testing.T) {
	code := "````text\n~~~\n```\n:::example\n::::\n````\n"
	for _, source := range []string{code + "\n:::actual\nBody\n:::\n", "::::actual\n" + code + "\nBody\n::::\n"} {
		doc := MustParse([]byte(source))
		blocks := doc.Root.Find(NodeCodeBlock)
		directives := doc.Root.Find(NodeContainerDirective)
		if !doc.StructureCertified() || len(directives) != 1 || directives[0].Attr("name") != "actual" ||
			len(blocks) != 1 || !strings.Contains(blocks[0].Literal, ":::example\n::::\n") {
			t.Fatalf("code delimiters changed directive boundaries:\n%s\n%+v", DumpTreeForSnapshot(doc.Root), doc.Diagnostics())
		}
	}
}
