package mdpp

import (
	"strings"
	"testing"
)

// parseDump parses src and returns the snapshot dump of the resulting AST.
func parseDump(t *testing.T, src string) string {
	t.Helper()
	doc, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	return DumpTreeForSnapshot(doc.AST())
}

// parseSlidesDump parses src, splits it into a deck, and dumps the AST.
func parseSlidesDump(t *testing.T, src string) string {
	t.Helper()
	doc, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	SplitSlides(doc)
	return DumpTreeForSnapshot(doc.AST())
}

// --- Step 11/12: slide split ---

// A top-level thematic break (`---` surrounded by blank lines) splits the
// document into NodeSlide containers. Note: a bare `a\n---\nb` is a setext
// heading per CommonMark, NOT a thematic break, so we use the blank-line
// form which parses to NodeThematicBreak.
func TestSlideSplitThematicBreak(t *testing.T) {
	got := parseSlidesDump(t, "a\n\n---\n\nb\n")
	want := strings.Join([]string{
		`(Document)`,
		`  (Slide)`,
		`    (Paragraph)`,
		`      (Text "a")`,
		`  (Slide)`,
		`    (Paragraph)`,
		`      (Text "b")`,
		``,
	}, "\n")
	if got != want {
		t.Errorf("slide split drifted\n--- want\n%s\n--- got\n%s", want, got)
	}
}

// A document with no separators yields a single slide wrapping all content.
func TestSlideSingleWhenNoSeparator(t *testing.T) {
	got := parseSlidesDump(t, "# Title\n\nbody\n")
	want := strings.Join([]string{
		`(Document)`,
		`  (Slide)`,
		`    (Heading level="1")`,
		`      (Text "Title")`,
		`    (Paragraph)`,
		`      (Text "body")`,
		``,
	}, "\n")
	if got != want {
		t.Errorf("single-slide drifted\n--- want\n%s\n--- got\n%s", want, got)
	}
}

// A `---` inside a fenced code block must NOT split slides: the fence is its
// own top-level node, so top-level-only splitting leaves it untouched.
func TestSlideSeparatorInsideFenceDoesNotSplit(t *testing.T) {
	got := parseSlidesDump(t, "```\na\n---\nb\n```\n")
	want := strings.Join([]string{
		`(Document)`,
		`  (Slide)`,
		"    (CodeBlock \"a\\n---\\nb\\n\")",
		``,
	}, "\n")
	if got != want {
		t.Errorf("fence separator split incorrectly\n--- want\n%s\n--- got\n%s", want, got)
	}
}

// Document frontmatter must stay a sibling at the document level (or inside
// the first slide as the deck-level frontmatter), and must NOT be swallowed
// such that it disappears. Here we assert it remains the first child of the
// document, ahead of any slide.
func TestSlideKeepsDocumentFrontmatter(t *testing.T) {
	got := parseSlidesDump(t, "---\ntitle: Deck\n---\n\nfirst\n\n---\n\nsecond\n")
	want := strings.Join([]string{
		`(Document)`,
		`  (Frontmatter "title: Deck")`,
		`  (Slide)`,
		`    (Paragraph)`,
		`      (Text "first")`,
		`  (Slide)`,
		`    (Paragraph)`,
		`      (Text "second")`,
		``,
	}, "\n")
	if got != want {
		t.Errorf("document frontmatter handling drifted\n--- want\n%s\n--- got\n%s", want, got)
	}
}

// SplitSlides must be idempotent: a second call on an already-split document
// must NOT re-wrap the existing slides into a nested slide layer. Two consumers
// of the same *Document (e.g. a deck compiler calling SplitSlides and a caller
// using Document.Slides) must not corrupt the tree.
func TestSplitSlidesIdempotent(t *testing.T) {
	doc, err := Parse([]byte("a\n\n---\n\nb\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	SplitSlides(doc)
	first := DumpTreeForSnapshot(doc.AST())
	SplitSlides(doc) // second call must be a no-op
	second := DumpTreeForSnapshot(doc.AST())
	want := strings.Join([]string{
		`(Document)`,
		`  (Slide)`,
		`    (Paragraph)`,
		`      (Text "a")`,
		`  (Slide)`,
		`    (Paragraph)`,
		`      (Text "b")`,
		``,
	}, "\n")
	if first != want {
		t.Errorf("first split drifted\n--- want\n%s\n--- got\n%s", want, first)
	}
	if second != first {
		t.Errorf("SplitSlides not idempotent: second call changed the tree\n--- after 1\n%s\n--- after 2\n%s", first, second)
	}
}

// Per-slide frontmatter: a YAML block immediately after a separator becomes
// that slide's frontmatter, stored in Attrs["frontmatter"], not a child.
func TestSlidePerSlideFrontmatter(t *testing.T) {
	got := parseSlidesDump(t, "first\n\n---\n\n```yaml\nlayout: center\n```\n\nsecond\n")
	// The yaml fence immediately after the separator is lifted onto the slide
	// as frontmatter; the remaining content stays as children.
	want := strings.Join([]string{
		`(Document)`,
		`  (Slide)`,
		`    (Paragraph)`,
		`      (Text "first")`,
		`  (Slide frontmatter="layout: center\n")`,
		`    (Paragraph)`,
		`      (Text "second")`,
		``,
	}, "\n")
	if got != want {
		t.Errorf("per-slide frontmatter drifted\n--- want\n%s\n--- got\n%s", want, got)
	}
}

func TestSlidesKeepOrdinaryRulesAndYAMLExamples(t *testing.T) {
	original := []byte(strings.ReplaceAll("before\n\n***\n\n- - -\n\n> ---\n\n```\n---\n```\n\n--- \n\n```yml\n- illustrative\n```\n\nfinal\n", "\n", "\r\n"))
	doc := MustParse(original)
	slides := doc.Slides()
	if len(slides) != 2 {
		t.Fatalf("slides = %d\n%s", len(slides), DumpTreeForSnapshot(doc.Root))
	}
	start, end, ok := doc.OriginalRange(original, slides[1].Range)
	want := "\r\n```yml\r\n- illustrative\r\n```\r\n\r\nfinal\r\n"
	if !ok || string(original[start:end]) != want {
		t.Fatalf("second slide range = [%d,%d), want %q", start, end, want)
	}
	if slides[1].Attr("frontmatter") != "" || slides[1].Children[0].Type != NodeCodeBlock {
		t.Fatalf("leading YAML example was lifted as metadata: %+v", slides[1])
	}
}

func TestStorySharesSlideBoundariesAndMetadata(t *testing.T) {
	source := "```yaml\nid: first\n```\n\n# Title\n\n***\n\n```yaml\nid: example\n```\n\n---\n\n```YAML\nid: final\n```\n"
	doc := MustParse([]byte(source))
	for _, split := range []bool{false, true} {
		if split {
			SplitSlides(doc)
		}
		index := IndexStory(doc)
		if len(index.Symbols) != 2 || index.Symbols[0].Name != "first" || index.Symbols[0].Scope != "slide:0" ||
			index.Symbols[1].Name != "final" || index.Symbols[1].Scope != "slide:1" {
			t.Fatalf("IndexStory (split = %v): %+v", split, index.Symbols)
		}
	}
}
