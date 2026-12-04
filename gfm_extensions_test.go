package mdpp

import (
	"slices"
	"strings"
	"testing"
)

func TestGFMBareAutolinkRangesAndBoundaries(t *testing.T) {
	raw := "😀 (https://example.org/a(b))).\r\n" +
		"See *www.example.com* and me+tag@host.example.\r\n" +
		"`https://example.org/code` [www.example.com](https://example.org/link)\r\n" +
		"mailto:me@host.example and xmpp:me@host.example/work@home.test.\r\n" +
		"Not linked: hello@bad+host.example, https://bad_host.example and prefixwww.example.org."
	doc := parseGFM(t, raw)
	links := doc.Root.Find(NodeLink)
	cases := []struct{ raw, href string }{
		{"https://example.org/a(b)", "https://example.org/a(b)"},
		{"www.example.com", "http://www.example.com"},
		{"me+tag@host.example", "mailto:me+tag@host.example"},
		{"[www.example.com](https://example.org/link)", "https://example.org/link"},
		{"mailto:me@host.example", "mailto:me@host.example"},
		{"xmpp:me@host.example/work@home.test", "xmpp:me@host.example/work@home.test"},
	}
	if len(links) != len(cases) {
		t.Fatalf("links: %s", fullNodeDump(doc.Root))
	}
	m, ok := doc.OriginalSourceMap([]byte(raw))
	if !ok {
		t.Fatal("source map missing")
	}
	for i, expected := range cases {
		span, ok := m.Span(links[i].Range)
		if !ok || raw[span.Start:span.End] != expected.raw || links[i].Attr("href") != expected.href {
			t.Errorf("link %d = %+v, want %+v", i, links[i], expected)
		}
	}
	without, _ := ParseWithOptions([]byte("https://example.org <https://example.org>"), ParseOptions{Profile: ProfileGFM, DisableBareAutolinks: true})
	if len(without.Root.Find(NodeLink)) != 1 {
		t.Fatal("literal autolink opt-out removed angle autolinks")
	}
}

func TestGFMTagFilterAndTableOutput(t *testing.T) {
	raw := "<strong> <title> <scripture> <Em>\n\n| A | B |\n| -- | --: |\n| `\\|` |\n| one | two | extra |\n"
	doc := parseGFM(t, raw)
	render := func(opts RenderOptions) string {
		whole, _ := Render(doc, opts)
		fragments, _, _ := RenderWithFragments(doc, opts)
		if string(whole) != string(fragments) {
			t.Fatalf("fragment and document renders differ for %+v", opts)
		}
		return string(whole)
	}
	out := render(RenderOptions{UnsafeHTML: true})
	for _, want := range []string{"<strong> &lt;title> <scripture> <Em>", `<th align="right">B</th>`, `<td><code>|</code></td><td align="right"></td>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q: %s", want, out)
		}
	}
	if strings.Contains(out, "extra") || strings.Contains(out, "mdpp-table") {
		t.Errorf("unexpected GFM table output: %s", out)
	}
	trusted := render(RenderOptions{UnsafeHTML: true, DisableGFMTagFilter: true})
	if !strings.Contains(trusted, "<title>") {
		t.Errorf("expected the explicit trusted opt-out to preserve HTML: %s", trusted)
	}
	safe := render(RenderOptions{})
	if strings.Contains(safe, "<strong>") || strings.Contains(safe, "<title>") {
		t.Errorf("safe HTML was passed through: %s", safe)
	}
}

func TestGFMTextareaKeepsAuthoredBytesAndHeadingBoundaries(t *testing.T) {
	raw := "<TEXTAREA>\r\n\r\n# heading inside!\r\n</script> & raw\r\n</TEXTAREA>\r\n# Heading outside?"
	doc := parseGFM(t, raw)
	blocks := doc.Root.Find(NodeHTMLBlock)
	if len(blocks) != 1 || !doc.StructureCertified() {
		t.Fatalf("textarea structure: %v\n%s", doc.Diagnostics(), fullNodeDump(doc.Root))
	}
	heading := doc.Headings()
	if len(heading) != 1 || heading[0].Text != "Heading outside?" {
		t.Fatalf("textarea headings = %+v", heading)
	}
	start, end, ok := doc.OriginalRange([]byte(raw), blocks[0].Range)
	if !ok || raw[start:end] != raw[:strings.LastIndex(raw, "# Heading")] ||
		blocks[0].Literal != strings.ReplaceAll(raw[start:end], "\r\n", "\n") {
		t.Fatalf("textarea bytes %d..%d: %q", start, end, blocks[0].Literal)
	}
}

func TestGFMReferenceInsideEmphasisHasOriginalSpan(t *testing.T) {
	raw := "*See [*guide*][REF]*\r\n\r\n[ref]: https://[::1]/a[b]\r\n"
	doc := parseGFM(t, raw)
	links := doc.Root.Find(NodeLink)
	if len(links) != 1 || len(doc.Root.Find(NodeEmphasis)) != 2 || links[0].Attr("resolved-ref") != "ref" {
		t.Fatalf("unexpected inline tree:\n%s", fullNodeDump(doc.Root))
	}
	start, end, ok := doc.OriginalRange([]byte(raw), links[0].Range)
	if !ok || raw[start:end] != "[*guide*][REF]" {
		t.Fatalf("reference byte range = %d..%d, %v", start, end, ok)
	}
	markup, _ := Render(doc, RenderOptions{})
	if !strings.Contains(string(markup), `href="https://[::1]/a%5Bb%5D"`) {
		t.Fatalf("IPv6 authority or path encoding changed: %s", markup)
	}
}

func TestGFMAngleAutolinksDisallowEnclosingLinks(t *testing.T) {
	doc, err := ParseWithOptions([]byte("[visit <https://example.org>](/visit) and [mail <a@example.org>](/outer)\n"), ParseOptions{Profile: ProfileGFM})
	if err != nil {
		t.Fatal(err)
	}
	html, err := Render(doc, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := "<p>[visit <a href=\"https://example.org\">https://example.org</a>](/visit) and [mail <a href=\"mailto:a@example.org\">a@example.org</a>](/outer)</p>\n"
	if string(html) != want {
		t.Fatalf("HTML = %s\nwant = %s", html, want)
	}
}

func TestGFMBareAutolinksStayOutsideUncertifiedSource(t *testing.T) {
	source := "Before www.before.org.\n<h2>\n# www.inside.org\n\nAfter www.after.org.\n"
	doc, err := ParseWithOptions([]byte(source), ParseOptions{Profile: ProfileGFM})
	if err != nil {
		t.Fatal(err)
	}
	if doc.StructureCertified() {
		t.Fatal("expected the unsupported HTML block to be diagnosed")
	}
	want := []string{"http://www.before.org", "http://www.after.org"}
	var got []string
	for _, node := range doc.Root.Find(NodeLink) {
		got = append(got, node.Attr("href"))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("autolinks = %v, want %v", got, want)
	}
}
