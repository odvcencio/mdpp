package mdpp

import (
	"html"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// renderNode recursively renders an AST node to HTML. Returns a string
// for convenience at the top level, but internally delegates to
// renderNodeInto which writes directly into a shared strings.Builder —
// that avoids the per-node fmt.Sprintf + intermediate string allocation
// that the previous implementation paid for every AST node.
func renderNode(r *Renderer, n *Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	renderNodeInto(r, &b, n)
	return r.secureOutput(b.String())
}

// renderNodeInto writes the HTML for n into b. Internal recursive
// entry point — callers that already have a builder should use this
// directly to avoid an intermediate string alloc per subtree.
func renderNodeInto(r *Renderer, b *strings.Builder, n *Node) {
	if n == nil {
		return
	}
	if r != nil && r.nodeRenderers != nil {
		if fn := r.nodeRenderers[n.Type]; fn != nil && fn(r, b, n) {
			return
		}
	}

	switch n.Type {
	case NodeDocument:
		renderChildrenInto(r, b, n)

	case NodeHeading:
		level := n.Attrs["level"]
		if level == "" {
			level = "1"
		}
		b.WriteString("<h")
		b.WriteString(level)
		if r.headingIDs || r.uniqueHeadingIDs {
			id, ok := r.outlineIDs[n]
			if !ok {
				id = slugify(collectNodeText(n))
			}
			b.WriteString(` id="`)
			b.WriteString(id)
			b.WriteByte('"')
		}
		writeSourceAttrs(r, b, n)
		b.WriteByte('>')
		renderChildrenInto(r, b, n)
		b.WriteString("</h")
		b.WriteString(level)
		b.WriteString(">\n")

	case NodeParagraph:
		b.WriteString("<p")
		writeSourceAttrs(r, b, n)
		b.WriteByte('>')
		if len(n.Children) == 0 && n.Literal != "" {
			// Parser budget fallbacks store their source in Literal. Keep it
			// visible as escaped paragraph text instead of emitting an empty p.
			b.WriteString(html.EscapeString(n.Literal))
		} else {
			renderChildrenInto(r, b, n)
		}
		b.WriteString("</p>\n")

	case NodeCodeBlock:
		lang := n.Attrs["language"]
		if r.highlightCode && lang != "" {
			if highlighted, ok := highlightCode(lang, n.Literal); ok {
				b.WriteString(`<pre`)
				writeSourceAttrs(r, b, n)
				b.WriteString(`><code class="language-`)
				b.WriteString(html.EscapeString(lang))
				b.WriteString(`">`)
				b.WriteString(highlighted)
				b.WriteString("</code></pre>\n")
				return
			}
		}
		code := html.EscapeString(n.Literal)
		if lang != "" {
			b.WriteString(`<pre`)
			writeSourceAttrs(r, b, n)
			b.WriteString(`><code class="language-`)
			b.WriteString(html.EscapeString(lang))
			b.WriteString(`">`)
			b.WriteString(code)
			b.WriteString("</code></pre>\n")
			return
		}
		b.WriteString("<pre")
		writeSourceAttrs(r, b, n)
		b.WriteString("><code>")
		b.WriteString(code)
		b.WriteString("</code></pre>\n")

	case NodeDiagram:
		r.renderDiagramInto(b, n)

	case NodeFrontmatter:
		return

	case NodeBlockquote:
		b.WriteString("<blockquote")
		writeSourceAttrs(r, b, n)
		b.WriteString(">\n")
		renderChildrenInto(r, b, n)
		b.WriteString("</blockquote>\n")

	case NodeList:
		tag := "ul"
		if n.Attrs != nil && n.Attrs["ordered"] == "true" {
			tag = "ol"
		}
		b.WriteByte('<')
		b.WriteString(tag)
		if tag == "ol" && n.Attrs != nil && n.Attrs["start"] != "" {
			b.WriteString(` start="`)
			b.WriteString(html.EscapeString(n.Attrs["start"]))
			b.WriteByte('"')
		}
		writeSourceAttrs(r, b, n)
		b.WriteString(">\n")
		renderChildrenInto(r, b, n)
		b.WriteString("</")
		b.WriteString(tag)
		b.WriteString(">\n")

	case NodeListItem:
		b.WriteString("<li")
		writeSourceAttrs(r, b, n)
		b.WriteByte('>')
		if n.Attrs["tight"] == "true" && len(n.Children) > 0 {
			if n.Children[0].Type != NodeParagraph {
				b.WriteByte('\n')
			}
			for _, child := range n.Children {
				if child.Type == NodeParagraph {
					renderChildrenInto(r, b, child)
				} else {
					renderNodeInto(r, b, child)
				}
			}
			b.WriteString("</li>\n")
			break
		}
		// Render children into a temporary builder so we can trim the
		// trailing newline cleanly. The child nodes are typically a
		// single paragraph so the temp cost is bounded.
		var inner strings.Builder
		renderChildrenInto(r, &inner, n)
		b.WriteString(strings.TrimRight(inner.String(), "\n"))
		b.WriteString("</li>\n")

	case NodeTable:
		renderTableInto(r, b, n)

	case NodeThematicBreak:
		b.WriteString("<hr")
		writeSourceAttrs(r, b, n)
		b.WriteString(" />\n")

	case NodeLink:
		rawHref := n.Attrs["href"]
		if _, hasHref := n.Attrs["href"]; !hasHref {
			if raw := n.Attrs["raw"]; raw != "" {
				b.WriteString(html.EscapeString(decodeMarkdownText(raw)))
			} else {
				renderChildrenInto(r, b, n)
			}
			return
		}
		href, ok := r.filterURL(URLKindLink, rawHref)
		if !ok {
			href = ""
		}
		href = html.EscapeString(percentEncodeMarkdownURL(href))
		title := n.Attrs["title"]
		b.WriteString(`<a href="`)
		b.WriteString(href)
		b.WriteByte('"')
		if title != "" {
			b.WriteString(` title="`)
			b.WriteString(html.EscapeString(title))
			b.WriteByte('"')
		}
		b.WriteByte('>')
		renderChildrenInto(r, b, n)
		b.WriteString("</a>")

	case NodeImage:
		if _, hasSrc := n.Attrs["src"]; !hasSrc {
			b.WriteString(html.EscapeString(decodeMarkdownText(n.Attrs["raw"])))
			return
		}
		src := n.Attrs["src"]
		if r.imageResolver != nil {
			src = r.imageResolver(src)
		}
		if filtered, ok := r.filterURL(URLKindImageSrc, src); ok {
			src = filtered
		} else {
			src = ""
		}
		alt := html.EscapeString(n.Attrs["alt"])
		src = html.EscapeString(percentEncodeMarkdownURL(src))
		title := n.Attrs["title"]
		if title != "" && !r.imageTitleAttr {
			b.WriteString(`<figure`)
			writeSourceAttrs(r, b, n)
			b.WriteString(`><img src="`)
			b.WriteString(src)
			b.WriteString(`" alt="`)
			b.WriteString(alt)
			b.WriteString(`" /><figcaption>`)
			b.WriteString(html.EscapeString(title))
			b.WriteString("</figcaption></figure>")
			return
		}
		b.WriteString(`<img`)
		writeSourceAttrs(r, b, n)
		b.WriteString(` src="`)
		b.WriteString(src)
		b.WriteString(`" alt="`)
		b.WriteString(alt)
		if title != "" {
			b.WriteString(`" title="`)
			b.WriteString(html.EscapeString(title))
		}
		b.WriteString(`" />`)

	case NodeEmphasis:
		b.WriteString("<em>")
		renderChildrenInto(r, b, n)
		b.WriteString("</em>")

	case NodeStrong:
		b.WriteString("<strong>")
		if r.flattenNestedStrong {
			renderStrongChildren(r, b, n)
		} else {
			renderChildrenInto(r, b, n)
		}
		b.WriteString("</strong>")

	case NodeStrikethrough:
		b.WriteString("<del>")
		renderChildrenInto(r, b, n)
		b.WriteString("</del>")

	case NodeCodeSpan:
		b.WriteString("<code>")
		b.WriteString(html.EscapeString(n.Literal))
		b.WriteString("</code>")

	case NodeText:
		b.WriteString(html.EscapeString(n.Literal))

	case NodeHTMLBlock, NodeHTMLInline:
		if r.unsafeHTML {
			raw := n.Literal
			if r.gfm && !r.disableGFMTagFilter && !r.sanitize {
				raw = gfmTagFilter.ReplaceAllString(raw, "&lt;$1")
			}
			b.WriteString(raw)
		} else {
			b.WriteString(html.EscapeString(n.Literal))
		}

	case NodeSoftBreak:
		if r.hardWraps {
			b.WriteString("<br />\n")
		} else {
			b.WriteByte('\n')
		}

	case NodeHardBreak:
		b.WriteString("<br />\n")

	case NodeAdmonition:
		adType := n.Attrs["type"]
		title := strings.ToUpper(adType)
		if n.Attrs["title"] != "" {
			title = n.Attrs["title"]
		}
		b.WriteString(`<div class="admonition admonition-`)
		b.WriteString(adType)
		b.WriteByte('"')
		writeSourceAttrs(r, b, n)
		b.WriteString(`><p class="admonition-title">`)
		renderAdmonitionTitleInto(r, b, title)
		b.WriteString("</p>")
		renderChildrenInto(r, b, n)
		b.WriteString("</div>\n")

	case NodeContainerDirective:
		renderContainerDirectiveInto(r, b, n)

	case NodeTaskListItem:
		renderTaskListItemInto(r, b, n)

	case NodeFootnoteRef:
		rawID := n.Attrs["id"]
		href, ok := r.filterURL(URLKindLink, "#fn-"+rawID)
		if !ok {
			href = ""
		}
		id := html.EscapeString(rawID)
		b.WriteString(`<sup><a class="footnote-ref" href="`)
		b.WriteString(html.EscapeString(href))
		b.WriteString(`" id="fnref-`)
		b.WriteString(id)
		b.WriteString(`">[`)
		b.WriteString(id)
		b.WriteString("]</a></sup>")

	case NodeFootnoteDef:
		rawID := n.Attrs["id"]
		href, ok := r.filterURL(URLKindLink, "#fnref-"+rawID)
		if !ok {
			href = ""
		}
		id := html.EscapeString(rawID)
		b.WriteString(`<section class="footnotes"><ol><li id="fn-`)
		b.WriteString(id)
		b.WriteString(`">`)
		renderChildrenInto(r, b, n)
		b.WriteString(` <a href="`)
		b.WriteString(html.EscapeString(href))
		b.WriteString(`">\u21a9</a></li></ol></section>`)
		b.WriteByte('\n')

	case NodeMathInline:
		if r.math == MathOmit {
			return
		}
		if r.math == MathRaw {
			b.WriteString(`\(`)
			b.WriteString(html.EscapeString(n.Literal))
			b.WriteString(`\)`)
			return
		}
		b.WriteString(`<span class="math-inline">`)
		b.WriteString(renderLatexMath(n.Literal))
		b.WriteString("</span>")

	case NodeMathBlock:
		if r.math == MathOmit {
			return
		}
		if r.math == MathRaw {
			b.WriteString(`\[`)
			b.WriteString(html.EscapeString(n.Literal))
			b.WriteString(`\]`)
			return
		}
		b.WriteString(`<div class="math-block">`)
		b.WriteString(renderLatexMath(n.Literal))
		b.WriteString("</div>\n")

	case NodeSuperscript:
		b.WriteString("<sup>")
		b.WriteString(html.EscapeString(n.Literal))
		b.WriteString("</sup>")

	case NodeSubscript:
		b.WriteString("<sub>")
		b.WriteString(html.EscapeString(n.Literal))
		b.WriteString("</sub>")

	case NodeEmoji:
		if r.wrapEmoji {
			code := n.Attrs["code"]
			b.WriteString(`<span class="emoji" role="img" aria-label="`)
			b.WriteString(html.EscapeString(code))
			b.WriteString(`">`)
			b.WriteString(n.Literal)
			b.WriteString("</span>")
		} else {
			b.WriteString(n.Literal)
		}

	case NodeTableOfContents:
		b.WriteString(`<nav class="mdpp-toc" aria-label="Table of contents"`)
		writeSourceAttrs(r, b, n)
		b.WriteString(">\n")
		if r.outlineTOC != nil {
			renderChildrenInto(r, b, r.outlineTOC)
		} else {
			renderChildrenInto(r, b, n)
		}
		b.WriteString("</nav>\n")

	case NodeDefinitionList:
		b.WriteString("<dl")
		writeSourceAttrs(r, b, n)
		b.WriteString(">\n")
		renderChildrenInto(r, b, n)
		b.WriteString("</dl>\n")

	case NodeDefinitionTerm:
		b.WriteString("<dt")
		writeSourceAttrs(r, b, n)
		b.WriteByte('>')
		renderChildrenInto(r, b, n)
		b.WriteString("</dt>\n")

	case NodeDefinitionDesc:
		b.WriteString("<dd")
		writeSourceAttrs(r, b, n)
		b.WriteByte('>')
		renderChildrenInto(r, b, n)
		b.WriteString("</dd>\n")

	case NodeAutoEmbed:
		rawSrc := n.Attrs["src"]
		embedSrc, ok := r.filterURL(URLKindEmbed, rawSrc)
		if !ok {
			embedSrc = ""
		}
		href, ok := r.filterURL(URLKindLink, rawSrc)
		if !ok {
			href = ""
		}
		src := html.EscapeString(embedSrc)
		displaySrc := html.EscapeString(rawSrc)
		provider := html.EscapeString(n.Attrs["provider"])
		b.WriteString(`<div class="mdpp-embed`)
		if provider != "" {
			b.WriteString(" mdpp-embed-")
			b.WriteString(provider)
		}
		b.WriteString(`" data-src="`)
		b.WriteString(src)
		b.WriteByte('"')
		if provider != "" {
			b.WriteString(` data-provider="`)
			b.WriteString(provider)
			b.WriteByte('"')
		}
		writeSourceAttrs(r, b, n)
		b.WriteString(`><a href="`)
		b.WriteString(html.EscapeString(href))
		b.WriteString(`">`)
		b.WriteString(displaySrc)
		b.WriteString("</a></div>\n")

	case NodeSlide:
		b.WriteString("<section class=\"slide\"")
		if fm := n.Attrs["frontmatter"]; fm != "" {
			b.WriteString(` data-frontmatter="`)
			b.WriteString(html.EscapeString(fm))
			b.WriteByte('"')
		}
		writeSourceAttrs(r, b, n)
		b.WriteString(">\n")
		renderChildrenInto(r, b, n)
		b.WriteString("</section>\n")

	case NodeComponent:
		// A GoSX component placeholder. The deck compiler replaces these with
		// rendered island output; the standalone HTML renderer emits a stable
		// custom-element host carrying the component name and props so the
		// document is still inspectable without the island runtime.
		name := n.Attrs["name"]
		b.WriteString("<gosx-component data-name=\"")
		b.WriteString(html.EscapeString(name))
		b.WriteByte('"')
		if props := n.Attrs["props"]; props != "" {
			b.WriteString(` data-props="`)
			b.WriteString(html.EscapeString(props))
			b.WriteByte('"')
		}
		writeSourceAttrs(r, b, n)
		if len(n.Children) == 0 {
			b.WriteString("></gosx-component>")
			return
		}
		b.WriteByte('>')
		renderChildrenInto(r, b, n)
		b.WriteString("</gosx-component>")

	case NodeExpression:
		// An interpolation hole. The deck compiler evaluates n.Literal against
		// the island scope; the standalone renderer emits a stable host so the
		// expression source survives a plain render.
		b.WriteString(`<gosx-expr>`)
		b.WriteString(html.EscapeString(n.Literal))
		b.WriteString("</gosx-expr>")

	default:
		renderChildrenInto(r, b, n)
	}
}

// renderChildrenInto writes the children of n into b without allocating
// an intermediate string per child.
func renderChildrenInto(r *Renderer, b *strings.Builder, n *Node) {
	for _, child := range n.Children {
		renderNodeInto(r, b, child)
	}
}

func writeSourceAttrs(r *Renderer, b *strings.Builder, n *Node) {
	if r == nil || !r.sourcePositions || n == nil || n.Range.StartLine == 0 {
		return
	}
	b.WriteString(` data-mdpp-source-start="`)
	b.WriteString(strconv.Itoa(n.Range.StartByte))
	b.WriteString(`" data-mdpp-source-end="`)
	b.WriteString(strconv.Itoa(n.Range.EndByte))
	b.WriteString(`" data-mdpp-source-line="`)
	b.WriteString(strconv.Itoa(n.Range.StartLine))
	b.WriteString(`" data-mdpp-source-col="`)
	b.WriteString(strconv.Itoa(n.Range.StartCol))
	b.WriteString(`" data-mdpp-source-end-line="`)
	b.WriteString(strconv.Itoa(n.Range.EndLine))
	b.WriteString(`" data-mdpp-source-end-col="`)
	b.WriteString(strconv.Itoa(n.Range.EndCol))
	b.WriteByte('"')
}

func renderTaskListItemInto(r *Renderer, b *strings.Builder, n *Node) {
	b.WriteString(`<li class="task-list-item"`)
	writeSourceAttrs(r, b, n)
	b.WriteString(`><input type="checkbox" disabled`)
	if n.Attrs["checked"] == "true" {
		b.WriteString(" checked")
	}
	b.WriteString(" />")
	if len(n.Children) == 1 && n.Children[0].Type == NodeParagraph {
		renderChildrenInto(r, b, n.Children[0])
		b.WriteString("</li>\n")
		return
	}
	var inner strings.Builder
	renderChildrenInto(r, &inner, n)
	b.WriteString(strings.TrimRight(inner.String(), "\n"))
	b.WriteString("</li>\n")
}

func renderContainerDirectiveInto(r *Renderer, b *strings.Builder, n *Node) {
	var body strings.Builder
	renderChildrenInto(r, &body, n)
	bodyHTML := body.String()
	if r.containerHTML != nil {
		b.WriteString(r.containerHTML(n, bodyHTML))
		return
	}

	name := strings.ToLower(n.Attrs["name"])
	if isAdmonitionContainer(name) {
		b.WriteString(`<div class="admonition admonition-`)
		b.WriteString(html.EscapeString(name))
		writeContainerCommonAttrs(b, n, name, false)
		writeSourceAttrs(r, b, n)
		b.WriteByte('>')
		title := n.Attrs["title"]
		if title == "" {
			title = strings.ToUpper(name)
		}
		b.WriteString(`<p class="admonition-title">`)
		renderAdmonitionTitleInto(r, b, title)
		b.WriteString("</p>")
		b.WriteString(bodyHTML)
		b.WriteString("</div>\n")
		return
	}

	if name == "details" {
		b.WriteString(`<details class="mdpp-container mdpp-container-details" data-mdpp-container="details"`)
		writeContainerIDAndExtraAttrs(b, n)
		writeSourceAttrs(r, b, n)
		b.WriteByte('>')
		if title := n.Attrs["title"]; title != "" {
			b.WriteString("<summary>")
			renderAdmonitionTitleInto(r, b, title)
			b.WriteString("</summary>")
		}
		b.WriteString(bodyHTML)
		b.WriteString("</details>\n")
		return
	}

	tagClass := "mdpp-container-" + classToken(name)
	if name == "column" || name == "col" {
		tagClass = "mdpp-col"
	}
	b.WriteString(`<div class="mdpp-container `)
	b.WriteString(tagClass)
	writeContainerCommonAttrs(b, n, name, true)
	writeSourceAttrs(r, b, n)
	b.WriteByte('>')
	if title := n.Attrs["title"]; title != "" {
		b.WriteString(`<p class="mdpp-container-title">`)
		renderAdmonitionTitleInto(r, b, title)
		b.WriteString("</p>")
	}
	b.WriteString(bodyHTML)
	b.WriteString("</div>\n")
}

func writeContainerCommonAttrs(b *strings.Builder, n *Node, name string, includeBaseData bool) {
	if class := strings.TrimSpace(n.Attrs["class"]); class != "" {
		b.WriteByte(' ')
		b.WriteString(html.EscapeString(class))
	}
	b.WriteByte('"')
	if includeBaseData {
		b.WriteString(` data-mdpp-container="`)
		b.WriteString(html.EscapeString(name))
		b.WriteByte('"')
	}
	writeContainerIDAndExtraAttrs(b, n)
}

func writeContainerIDAndExtraAttrs(b *strings.Builder, n *Node) {
	if id := n.Attrs["id"]; id != "" {
		b.WriteString(` id="`)
		b.WriteString(html.EscapeString(id))
		b.WriteByte('"')
	}
	// Free-form key=value attributes are intentionally not emitted yet; the
	// parsed JSON is preserved in Attrs["attrs"] for downstream tools.
}

func isAdmonitionContainer(name string) bool {
	switch strings.ToLower(name) {
	case "note", "tip", "warning", "caution", "important":
		return true
	default:
		return false
	}
}

func renderAdmonitionTitleInto(r *Renderer, b *strings.Builder, title string) {
	root := newNode(NodeDocument)
	source := []byte(title)
	root.Children = parseInlineAt(title, source, 0, nil)
	processInlineMath(root, source)
	processSuperscripts(root, source)
	processEmojiShortcodes(root, source)

	titleRenderer := *r
	titleRenderer.unsafeHTML = false
	titleRenderer.hardWraps = false
	renderChildrenInto(&titleRenderer, b, root)
}

// Tagfilter is the GFM HTML rendering rule. The sanitizer applies its
// separate allow-list directly to raw HTML when enabled.
var gfmTagFilter = regexp.MustCompile(`(?i)<(/?(?:title|textarea|style|xmp|iframe|noembed|noframes|script|plaintext)(?:[\t\n\r\f />]|$))`)

// Keep sparse input from producing unbounded synthetic output.
const maxImplicitTableCells = 1 << 19

func renderTableInto(r *Renderer, b *strings.Builder, n *Node) {
	aligns := parseTableAligns(n.Attrs["align"])
	hasAlign := false
	for _, a := range aligns {
		if a != "" {
			hasAlign = true
			break
		}
	}

	// Responsive wrapper: a <div> with overflow-x:auto via CSS class.
	if r.gfm {
		b.WriteString("<table")
		writeSourceAttrs(r, b, n)
		b.WriteString(">\n")
	} else {
		b.WriteString(`<div class="mdpp-table"`)
		writeSourceAttrs(r, b, n)
		b.WriteString(">\n<table>\n")
	}

	// Emit <colgroup> when any column has alignment so CSS can target
	// columns and screen readers see semantic structure.
	if hasAlign && !r.gfm {
		b.WriteString("<colgroup>\n")
		for _, a := range aligns {
			if a == "" {
				b.WriteString("<col />\n")
				continue
			}
			b.WriteString(`<col style="text-align:`)
			b.WriteString(a)
			b.WriteString(`" />` + "\n")
		}
		b.WriteString("</colgroup>\n")
	}

	hasBody := false
	padLeft := min(maxImplicitTableCells, max(0, n.Range.EndByte-n.Range.StartByte)*32)
	for i, row := range n.Children {
		if row.Type != NodeTableRow {
			continue
		}
		if i == 0 {
			b.WriteString("<thead>\n<tr>")
			for ci, cell := range row.Children {
				b.WriteString("<th")
				if !r.gfm {
					b.WriteString(` scope="col"`)
				}
				writeTableAlignAttr(b, aligns, ci, r.gfm)
				b.WriteByte('>')
				renderChildrenInto(r, b, cell)
				b.WriteString("</th>")
			}
			b.WriteString("</tr>\n</thead>\n")
			continue
		}
		if !hasBody {
			b.WriteString("<tbody>\n")
			hasBody = true
		}
		b.WriteString("<tr>")
		columns := len(row.Children)
		if r.gfm {
			width := len(n.Children[0].Children)
			columns = min(width, columns+padLeft)
			padLeft -= max(0, columns-len(row.Children))
		}
		for ci := 0; ci < columns; ci++ {
			b.WriteString("<td")
			writeTableAlignAttr(b, aligns, ci, r.gfm)
			b.WriteByte('>')
			if ci < len(row.Children) {
				renderChildrenInto(r, b, row.Children[ci])
			}
			b.WriteString("</td>")
		}
		b.WriteString("</tr>\n")
	}
	if hasBody {
		b.WriteString("</tbody>\n")
	}
	b.WriteString("</table>\n")
	if !r.gfm {
		b.WriteString("</div>\n")
	}
}

// parseTableAligns splits the NodeTable `align` attribute ("left,center,,right")
// into its per-column slice. Unset columns render as empty strings.
func parseTableAligns(attr string) []string {
	if attr == "" {
		return nil
	}
	aligns := strings.Split(attr, ",")
	for i, value := range aligns {
		switch value {
		case "left", "center", "right":
		default:
			aligns[i] = ""
		}
	}
	return aligns
}

// writeTableAlignAttr emits ` style="text-align:<value>"` on a cell when
// the corresponding column declares an alignment. Noop otherwise.
func writeTableAlignAttr(b *strings.Builder, aligns []string, idx int, gfm bool) {
	if idx >= len(aligns) {
		return
	}
	a := aligns[idx]
	if a == "" {
		return
	}
	if gfm {
		b.WriteString(` align="`)
	} else {
		b.WriteString(` style="text-align:`)
	}
	b.WriteString(a)
	b.WriteByte('"')
}

func (r *Renderer) renderDiagramInto(b *strings.Builder, n *Node) {
	// sirena fences render to inline SVG when a SirenaRenderer is wired
	// (cmd/mdpp wires sirena.fence.Render). On renderer failure or an empty
	// result, fall through to the source-passthrough below so content is
	// never lost — matching the mermaid path.
	if n.Attrs["syntax"] == "sirena" && r != nil && r.sirenaRenderer != nil {
		if r.renderSirenaInto(b, n) {
			return
		}
	}

	syntax := n.Attrs["syntax"]
	if syntax == "" {
		syntax = "diagram"
	}
	kind := n.Attrs["kind"]
	if kind == "" {
		kind = syntax
	}
	language := n.Attrs["language"]
	if language == "" {
		language = syntax
	}
	codeLanguage := normalizedFenceLanguage(language)
	if codeLanguage == "" {
		codeLanguage = syntax
	}

	b.WriteString(`<figure class="mdpp-diagram mdpp-diagram-`)
	b.WriteString(classToken(syntax))
	b.WriteString(` mdpp-diagram-`)
	b.WriteString(classToken(kind))
	b.WriteString(`" data-diagram-syntax="`)
	b.WriteString(html.EscapeString(syntax))
	b.WriteString(`" data-diagram-kind="`)
	b.WriteString(html.EscapeString(kind))
	b.WriteString(`">`)
	b.WriteString(`<pre><code class="language-`)
	b.WriteString(html.EscapeString(codeLanguage))
	b.WriteString(`">`)
	b.WriteString(html.EscapeString(n.Literal))
	b.WriteString("</code></pre></figure>\n")
}

func classToken(value string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevDash = false
			continue
		}
		if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// collectNodeText recursively extracts plain text from a node tree.
func collectNodeText(n *Node) string {
	if n == nil {
		return ""
	}
	if n.Type == NodeText {
		return n.Literal
	}
	if n.Type == NodeCodeSpan {
		return n.Literal
	}
	var sb strings.Builder
	for _, c := range n.Children {
		sb.WriteString(collectNodeText(c))
	}
	return sb.String()
}

// slugify converts text into a URL-friendly ID string.
func slugify(s string) string {
	var sb strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(r)
			prevDash = false
		} else if r == ' ' || r == '-' || r == '_' {
			if !prevDash && sb.Len() > 0 {
				sb.WriteByte('-')
				prevDash = true
			}
		}
	}
	result := sb.String()
	result = strings.TrimRight(result, "-")
	return result
}

// Slugify converts heading text into the renderer's auto-generated id.
func Slugify(s string) string {
	return slugify(s)
}

func renderStrongChildren(r *Renderer, b *strings.Builder, n *Node) {
	for _, child := range n.Children {
		if child.Type == NodeStrong && r.nodeRenderers[NodeStrong] == nil {
			renderStrongChildren(r, b, child)
		} else {
			renderNodeInto(r, b, child)
		}
	}
}

// CommonMark percent-encodes backticks, backslashes, and UTF-8 bytes in link
// destinations while leaving URL punctuation and existing escapes intact.
func percentEncodeMarkdownURL(raw string) string {
	var out strings.Builder
	open, close := urlIPv6Brackets(raw)
	safe := func(i int) bool {
		b := raw[i]
		if b == '[' || b == ']' {
			return i == open || i == close
		}
		return b >= 0x20 && b < 0x7f && !strings.ContainsRune(" `\\\"<>", rune(b))
	}
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if safe(i) {
			continue
		}
		if out.Len() == 0 {
			out.Grow(len(raw) + 8)
			out.WriteString(raw[:i])
		}
		const hexDigits = "0123456789ABCDEF"
		out.WriteByte('%')
		out.WriteByte(hexDigits[b>>4])
		out.WriteByte(hexDigits[b&15])
		if i+1 < len(raw) {
			// Continue copying plain bytes from the next iteration.
			for i+1 < len(raw) && safe(i+1) {
				i++
				out.WriteByte(raw[i])
			}
		}
	}
	if out.Len() == 0 {
		return raw
	}
	return out.String()
}

func urlIPv6Brackets(raw string) (int, int) {
	start := 0
	if strings.HasPrefix(raw, "//") {
		start = 2
	} else if sep := strings.Index(raw, "://"); sep > 0 && validURLScheme(raw[:sep]) {
		start = sep + 3
	} else {
		return -1, -1
	}
	host := raw[start:]
	if end := strings.IndexAny(host, "/?#"); end >= 0 {
		host = host[:end]
	}
	if at := strings.LastIndexByte(host, '@'); at >= 0 {
		start += at + 1
		host = host[at+1:]
	}
	if len(host) > 0 && host[0] == '[' {
		if end := strings.IndexByte(host, ']'); end > 1 {
			if addr, err := netip.ParseAddr(host[1:end]); err == nil && addr.Is6() {
				return start, start + end
			}
		}
	}
	return -1, -1
}
