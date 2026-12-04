package mdpp

import (
	"fmt"
	"strings"
	"testing"
)

func TestDeepListGrammarPreservesBlockItems(t *testing.T) {
	for _, profile := range []ParseProfile{ProfileMarkdownPlus, ProfileGFM} {
		for _, tc := range []struct {
			first string
			kind  NodeType
		}{
			{"- [x] checked", NodeTaskListItem},
			{"- [ ] unchecked", NodeTaskListItem},
			{"- # Nested heading", NodeHeading},
			{"- <!-- nested comment -->", NodeHTMLBlock},
			{"- plain", NodeParagraph},
		} {
			t.Run(fmt.Sprintf("%s/%s", profile, tc.first), func(t *testing.T) {
				var input strings.Builder
				input.WriteString(tc.first + "\r\n")
				for level := 1; level < 12; level++ {
					fmt.Fprintf(&input, "%s- level %d\r\n", strings.Repeat("  ", level), level+1)
				}
				input.WriteString("\r\n# Following heading")
				raw := []byte(input.String())
				doc, err := ParseWithOptions(raw, ParseOptions{Profile: profile})
				if err != nil {
					t.Fatal(err)
				}
				if !doc.StructureCertified() {
					t.Fatalf("diagnostics = %v", doc.Diagnostics())
				}
				if len(doc.Root.Find(NodeList)) != 12 {
					t.Fatalf("expected 12 nested lists:\n%s", fullNodeDump(doc.Root))
				}
				block := doc.Root.Find(tc.kind)
				if len(block) == 0 {
					t.Fatalf("missing first block %v:\n%s", tc.kind, fullNodeDump(doc.Root))
				}
				start, end, ok := doc.OriginalRange(raw, block[0].Range)
				wantStart := 2
				if tc.kind == NodeTaskListItem {
					wantStart = 0
				}
				if !ok || start != wantStart || end < len(tc.first) {
					t.Fatalf("unexpected first block range %d..%d, valid %v", start, end, ok)
				}
				outline := doc.Outline(raw)
				last := outline[len(outline)-1]
				if last.Text != "Following heading" || !last.Editable || string(raw[last.Section.Start:last.Section.End]) != "# Following heading" {
					t.Fatalf("following heading = %+v", last)
				}
			})
		}
	}
}
