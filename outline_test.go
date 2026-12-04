package mdpp

import (
	"slices"
	"strings"
	"testing"
)

func TestOutlineOriginalSpansAndIDs(t *testing.T) {
	raw := []byte("[[toc]]\r\n\r\n  # A\r\nα\r\n\r\n> ## Quoted\n\n## Child\rchild\n\nA\r\n=\r\nβ\n\n# A-2\r\n\n# !!!\r\n\n# Section")
	doc := MustParse(raw)
	outline := doc.Outline(raw)
	var ids []string
	for _, h := range outline {
		ids = append(ids, h.ID)
	}
	wantIDs := []string{"a", "quoted", "child", "a-3", "a-2", "section-2", "section"}
	if !slices.Equal(ids, wantIDs) {
		t.Fatalf("IDs = %v, want %v\n%s", ids, wantIDs, fullNodeDump(doc.Root))
	}
	for i, want := range map[int]string{
		0: "  # A\r\nα\r\n\r\n> ## Quoted\n\n## Child\rchild\n\n",
		2: "## Child\rchild\n\n",
		3: "A\r\n=\r\nβ\n\n",
		6: "# Section",
	} {
		entry := outline[i]
		if !entry.Editable || string(raw[entry.Section.Start:entry.Section.End]) != want {
			t.Errorf("%s section = %+v, want %q", entry.ID, entry, want)
		}
	}
	quote := outline[1]
	if quote.Container != NodeBlockquote || quote.Editable || !quote.HasHeadingSpan ||
		!strings.HasPrefix(string(raw[quote.HeadingSpan.Start:quote.HeadingSpan.End]), "## Quoted") {
		t.Errorf("quote = %+v", quote)
	}
	if setext := outline[3]; string(raw[setext.Body.Start:setext.Body.End]) != "β\n\n" {
		t.Errorf("Setext body = %+v", setext.Body)
	}
	r := NewRenderer(WithUniqueHeadingIDs(true))
	html := r.Render(doc)
	fragmentHTML, _ := r.RenderWithFragments(doc)
	if html != fragmentHTML {
		t.Fatal("fragment and document renders differ")
	}
	for _, id := range wantIDs {
		if strings.Count(html, ` id="`+id+`"`) != 1 || !strings.Contains(html, `href="#`+id+`"`) {
			t.Errorf("anchor and TOC disagree for %q:\n%s", id, html)
		}
	}
	if legacy, _ := Render(doc, RenderOptions{HeadingIDs: true}); strings.Count(string(legacy), ` id="a"`) != 2 {
		t.Errorf("legacy anchors changed:\n%s", legacy)
	}
}

func TestOutlineWithholdsEditSpansWhenStructureIsUncertain(t *testing.T) {
	raw := []byte("# Heading\n\nbody\n")
	doc := MustParse(raw)
	doc.diagnostics = append(doc.diagnostics, Diagnostic{Code: DiagSyntaxRecovery, Range: doc.Root.Range})
	h := doc.Outline(raw)[0]
	if h.Editable || !h.HasHeadingSpan || h.Section != (ByteSpan{}) {
		t.Fatalf("uncertified outline = %+v", h)
	}
	h = doc.Outline([]byte("# Another\n\nbody\n"))[0]
	if h.Editable || h.HasHeadingSpan {
		t.Fatalf("mismatched input outline = %+v", h)
	}
}
