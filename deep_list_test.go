package mdpp

import "testing"

// deepListParsers are the parsers that the deep-list test runs against.
var deepListParsers = []struct {
	name string
	fn   func([]byte) (*Document, error)
	// buildsPlain: the default profile guards its deep-list shortcut so a list
	// with block syntax falls back to reporting the list, while the GFM profile
	// relies on the grammar directly (which parses 6-level nested lists cleanly
	// in gotreesitter v0.59.0+).
	buildsPlain bool
}{
	{"default profile", Parse, true},
	{"gfm profile", func(src []byte) (*Document, error) { return ParseWithOptions(src, ParseOptions{Profile: ProfileGFM}) }, false},
}

const deepListTail = "\n  - a\n    - a\n      - a\n        - a\n          - a\n"

// The default profile's deep-list shortcut reads item text as inline text, so
// an item that holds a block must not be built by that shortcut: it is reported
// over its whole range. In the GFM profile, the grammar reads the nested list
// directly and preserves the block structure (task item, heading, HTML block).
func TestDeepListWithBlocksIsReportedNotMisread(t *testing.T) {
	for _, parse := range deepListParsers {
		firsts := []string{"- [x] a", "- [ ] a", "- # h", "- <!-- c -->"}
		if parse.buildsPlain {
			// The shortcut's own guard: every first item that could be a block.
			firsts = append(firsts, "- > q", "- ```", "- ---", "- - a", "- 1. a", "- [a]: /u", "- | a |", "- :::", "- $$")
		}
		for _, first := range firsts {
			src := first + deepListTail
			doc, err := parse.fn([]byte(src))
			if err != nil {
				t.Fatal(err)
			}
			if !parse.buildsPlain {
				if len(doc.Diagnostics()) != 0 {
					t.Errorf("%s: %q: unexpected diagnostics %v:\n%s", parse.name, src, doc.Diagnostics(), fullNodeDump(doc.Root))
				}
				switch first {
				case "- [x] a", "- [ ] a":
					if len(doc.Root.Find(NodeTaskListItem)) != 1 {
						t.Errorf("%s: %q: expected 1 TaskListItem:\n%s", parse.name, src, fullNodeDump(doc.Root))
					}
				case "- # h":
					if len(doc.Root.Find(NodeHeading)) != 1 {
						t.Errorf("%s: %q: expected 1 Heading:\n%s", parse.name, src, fullNodeDump(doc.Root))
					}
				case "- <!-- c -->":
					if len(doc.Root.Find(NodeHTMLBlock)) != 1 && len(doc.Root.Find(NodeHTMLInline)) != 1 {
						t.Errorf("%s: %q: expected HTML comment node:\n%s", parse.name, src, fullNodeDump(doc.Root))
					}
				}
				continue
			}
			covered := false
			for _, d := range doc.Diagnostics() {
				if d.Range.StartByte == 0 && d.Range.EndByte >= len(src)-1 {
					covered = true
				}
			}
			if !covered {
				t.Errorf("%s: %q: no diagnostic covers the list:\n%s", parse.name, src, fullNodeDump(doc.Root))
			}
			if len(doc.Root.Find(NodeListItem)) > 0 && len(doc.Diagnostics()) == 0 {
				t.Errorf("%s: %q: list items without a diagnostic:\n%s", parse.name, src, fullNodeDump(doc.Root))
			}
		}
	}
}

// A deep list of plain items is still built, without a diagnostic, including
// items that only look like block syntax at a glance.
func TestDeepListOfPlainItemsIsStillBuilt(t *testing.T) {
	for _, parse := range deepListParsers {
		for _, first := range []string{"- a", "- *a* b", "- **a**", "- +1 vote", "- 2024 a", "- 1.5 a", "- a <!-- c --> b", "- a # b", "- -a"} {
			src := first + deepListTail
			doc, err := parse.fn([]byte(src))
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.Diagnostics()) != 0 || len(doc.Root.Find(NodeListItem)) != 6 {
				t.Errorf("%s: %q: %d items, diagnostics %v:\n%s", parse.name, src, len(doc.Root.Find(NodeListItem)), doc.Diagnostics(), fullNodeDump(doc.Root))
			}
		}
	}
}
