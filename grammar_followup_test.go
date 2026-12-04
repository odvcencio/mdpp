package mdpp

import (
	"strings"
	"testing"

	gotreesitter "github.com/odvcencio/gotreesitter"
)

func TestFenceIndentAndLiteralCloserAcrossProfiles(t *testing.T) {
	for _, opts := range []ParseOptions{{}, {Profile: ProfileGFM}} {
		for _, test := range []struct{ source, code string }{
			{"  ```text\n  bold\n   adjacent\n  ```\n", "bold\n adjacent\n"},
			{"```text\nplain\n    ```\n# literal\n```\n\n# After\n", "plain\n    ```\n# literal\n"},
			{"\n    \n    one\n  \n    two\n    \n\n", "one\n\ntwo\n"},
		} {
			source := []byte(strings.ReplaceAll(test.source, "\n", "\r\n"))
			doc, err := ParseWithOptions(source, opts)
			if err != nil {
				t.Fatal(err)
			}
			code := doc.Root.Find(NodeCodeBlock)
			if !doc.StructureCertified() || len(code) != 1 || code[0].Literal != test.code {
				t.Fatalf("%s parse of %q: %s, diagnostics %+v", opts.Profile, source, DumpTreeForSnapshot(doc.Root), doc.Diagnostics())
			}
			start, end, ok := doc.OriginalRange(source, code[0].Range)
			if !ok || strings.Contains(string(source[start:end]), "# After") {
				t.Fatalf("%s code range crosses the following block: %+v", opts.Profile, code[0].Range)
			}
		}
	}
}

func TestHardBreakContinuationIndentIsSyntactic(t *testing.T) {
	for _, marker := range []string{"  ", "\\"} {
		doc := MustParse([]byte("before" + marker + "\n     after *tail*\n"))
		out, err := Render(doc, RenderOptions{})
		if err != nil || !strings.Contains(string(out), "<br") ||
			!strings.Contains(string(out), "\nafter <em>tail</em>") {
			t.Fatalf("hard break render = %q, %v", out, err)
		}
	}
}

func TestATXRepairUsesOwningHeadingSource(t *testing.T) {
	for _, profile := range []ParseProfile{ProfileMarkdownPlus, ProfileGFM} {
		for _, ending := range []string{"\n", "\r\n"} {
			source := []byte(strings.ReplaceAll("> # Inner\n\n# Top title!\n\n## <pre>Tail</pre>\n", "\n", ending))
			doc, err := ParseWithOptions(source, ParseOptions{Profile: profile})
			if err != nil {
				t.Fatal(err)
			}
			headings := doc.Root.Find(NodeHeading)
			if !doc.StructureCertified() || len(headings) != 3 || collectNodeText(headings[0]) != "Inner" || collectNodeText(headings[1]) != "Top title!" {
				t.Fatalf("%s unexpected heading structure:\n%s\n%+v", profile, DumpTreeForSnapshot(doc.Root), doc.Diagnostics())
			}
			for _, heading := range headings {
				for _, child := range heading.Children {
					if child.HasSourceRange() && (child.Range.StartByte < heading.Range.StartByte || child.Range.EndByte > heading.Range.EndByte) {
						t.Fatalf("%s reparsed heading child escaped its parent: %+v in %+v", profile, child.Range, heading.Range)
					}
				}
			}
		}
	}
}

func TestDirectiveScansRespectLiteralBlocksAndAlertBoundaries(t *testing.T) {
	for _, source := range []string{
		"<!--\n:::fake\n# Private\n:::\n-->\n",
		"<pre>\n:::fake\n> [!NOTE]\nverbatim\n:::\n</pre>\n",
	} {
		doc := MustParse([]byte(source))
		html := doc.Root.Find(NodeHTMLBlock)
		if len(doc.Root.Find(NodeContainerDirective)) != 0 || len(doc.Root.Find(NodeHeading)) != 0 ||
			len(html) != 1 || html[0].Literal != source {
			t.Fatalf("literal block changed:\n%s", DumpTreeForSnapshot(doc.Root))
		}
	}

	source := ":::note\n<pre>\n:::\n</pre>\n\n> [!NOTE]\nbody\n:::\n\n# Outside\n"
	doc := MustParse([]byte(source))
	directives := doc.Root.Find(NodeContainerDirective)
	if !doc.StructureCertified() || len(directives) != 1 ||
		len(directives[0].Find(NodeHeading)) != 0 || len(doc.Root.Find(NodeHeading)) != 1 ||
		directives[0].Range.EndByte > strings.Index(source, "# Outside") {
		t.Fatalf("literal or alert changed directive boundaries:\n%s\n%+v", DumpTreeForSnapshot(doc.Root), doc.Diagnostics())
	}

	const codeSource = "````\n```\n> [!NOTE]\nverbatim\n````\n"
	blocks := MustParse([]byte(codeSource)).Root.Find(NodeCodeBlock)
	if len(blocks) != 1 || blocks[0].Literal != "```\n> [!NOTE]\nverbatim\n" {
		t.Fatalf("alert lowering changed fenced code: %+v", blocks)
	}
}

func TestOnlyDocumentOriginCanContainFrontmatter(t *testing.T) {
	for _, source := range []string{
		":::note\n---\ntitle: visible\n---\nbody\n:::\n",
		":::note\nbody\n:::\n---\ntitle: visible\n---\nafter\n",
		"> ---\n> title: visible\n> ---\n> after\n",
	} {
		doc := MustParse([]byte(source))
		html, err := Render(doc, RenderOptions{})
		if err != nil || len(doc.Root.Find(NodeFrontmatter)) != 0 || !strings.Contains(string(html), "title: visible") {
			t.Fatalf("fragment content lost to frontmatter: %q, %v", html, err)
		}
	}
	doc := MustParse([]byte("---\ntitle: Real\n---\n\n:::note\nbody\n:::\n"))
	if got := doc.Frontmatter()["title"]; got != "Real" {
		t.Fatalf("document frontmatter title = %v", got)
	}
}

func TestReferencesUseFirstDefinitionAcrossDirectiveFragments(t *testing.T) {
	for _, source := range []string{
		"[label]\n\n:::note\nbody\n:::\n\n[label]: /first\n",
		"[label]: /first\n\n:::note\n[label]\n\n[label]: /second\n:::\n",
		":::note\n[label]: /first\n:::\n\n[label]\n\n[label]: /second\n",
	} {
		doc := MustParse([]byte(source))
		links := doc.Root.Find(NodeLink)
		if len(links) != 1 || links[0].Attr("href") != "/first" {
			t.Fatalf("fragment reference misresolved:\n%s", DumpTreeForSnapshot(doc.Root))
		}
	}
}

func TestCachedFragmentsRememberReferenceDefinitions(t *testing.T) {
	for _, source := range []string{
		"<pre>html</pre>\n\n[label]: /first\n\n<pre>more</pre>\n\n[label]\n",
		":::note\nhtml\n\n[label]: /first\n:::\n\n[label]\n",
	} {
		p := NewParser()
		doc, err := p.Parse([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		start := strings.Index(source, "html")
		row, col := sourceLineCol([]byte(source), start)
		editedSource := []byte(source[:start] + "Html" + source[start+4:])
		edited, err := p.ParseIncremental(editedSource, gotreesitter.InputEdit{
			StartByte: uint32(start), OldEndByte: uint32(start + 1), NewEndByte: uint32(start + 1),
			StartPoint:  gotreesitter.Point{Row: uint32(row - 1), Column: uint32(col - 1)},
			OldEndPoint: gotreesitter.Point{Row: uint32(row - 1), Column: uint32(col)},
			NewEndPoint: gotreesitter.Point{Row: uint32(row - 1), Column: uint32(col)},
		})
		p.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range []*Document{doc, edited, MustParse(editedSource)} {
			links := d.Root.Find(NodeLink)
			if len(links) != 1 || links[0].Attr("href") != "/first" {
				t.Fatalf("fragment cache lost the reference:\n%s", DumpTreeForSnapshot(d.Root))
			}
		}
	}
}

func TestEscapedOrEntityDelimitersRemainLiteral(t *testing.T) {
	for _, example := range []struct {
		text string
		node NodeType
	}{
		{`\$expr$`, NodeMathInline},
		{`$$expr\$$`, NodeMathBlock},
		{`$expr\$`, NodeMathInline},
		{`&dollar;expr&dollar;`, NodeMathInline},
		{`\^raised^`, NodeSuperscript},
		{`\:smile:`, NodeEmoji},
		{`\{expr}`, NodeExpression},
		{`&#123;expr&#125;`, NodeExpression},
		{`\<Badge />`, NodeComponent},
		{`&lt;Badge /&gt;`, NodeComponent},
		{`\[[toc]]`, NodeTableOfContents},
		{`\[[embed:https://example.test]]`, NodeAutoEmbed},
	} {
		doc := MustParse([]byte(example.text + "\n"))
		if len(doc.Root.Find(example.node)) != 0 {
			t.Errorf("%q activated %s:\n%s", example.text, example.node, DumpTreeForSnapshot(doc.Root))
		}
	}

	doc := MustParse([]byte(`\$literal $value$ \^escaped ^2^ \:smile: :smile:`))
	for _, nodeType := range []NodeType{NodeMathInline, NodeSuperscript, NodeEmoji} {
		if nodes := doc.Root.Find(nodeType); len(nodes) != 1 {
			t.Errorf("expected one authored %s after escaped text:\n%s", nodeType, DumpTreeForSnapshot(doc.Root))
		}
	}
}

func TestTextareaBlocksWithinListsAndQuotes(t *testing.T) {
	for _, profile := range []ParseProfile{ProfileMarkdownPlus, ProfileGFM} {
		for _, source := range []string{
			"- <textarea>\n\n  # hidden!\n  </textarea>\n\n  # outside\n",
			"- <textarea>\n  x\n  </textarea>\n  # outside\n",
			"- first\n\n  <textarea>\n  body\n  </textarea>\n\n# outside\n",
			"> <textarea>\n>\n> # hidden\n> </textarea>\n>\n> # outside\n",
		} {
			doc, err := ParseWithOptions([]byte(source), ParseOptions{Profile: profile})
			if err != nil {
				t.Fatal(err)
			}
			headings := doc.Root.Find(NodeHeading)
			blocks := doc.Root.Find(NodeHTMLBlock)
			if !doc.StructureCertified() || len(headings) != 1 || collectNodeText(headings[0]) != "outside" ||
				len(blocks) != 1 || !strings.Contains(blocks[0].Literal, "</textarea>") {
				t.Fatalf("%s raw text crossed its boundary:\n%s\n%+v", profile, DumpTreeForSnapshot(doc.Root), doc.Diagnostics())
			}
		}
		doc, err := ParseWithOptions([]byte("- before <textarea>inline</textarea>\n\n  # outside\n"), ParseOptions{Profile: profile})
		if err != nil || len(doc.Root.Find(NodeHTMLInline)) != 2 || len(doc.Root.Find(NodeHTMLBlock)) != 0 {
			t.Fatalf("%s inline textarea changed: %s, %v", profile, DumpTreeForSnapshot(doc.Root), err)
		}
	}
}

func TestNestedRawHTMLDoesNotLowerAlertLikeText(t *testing.T) {
	for _, tag := range []string{"pre", "textarea"} {
		raw := "<" + tag + ">\n  > [!NOTE]\n  verbatim\n  </" + tag + ">\n"
		doc := MustParse([]byte("- " + raw + "\n  # outside\n"))
		blocks := doc.Root.Find(NodeHTMLBlock)
		if !doc.StructureCertified() || len(blocks) != 1 || blocks[0].Literal != raw ||
			len(doc.Root.Find(NodeAdmonition)) != 0 || len(doc.Root.Find(NodeHeading)) != 1 {
			t.Fatalf("alert lowering changed a nested raw block:\n%s\n%+v", DumpTreeForSnapshot(doc.Root), doc.Diagnostics())
		}
	}
}
