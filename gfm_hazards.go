package mdpp

import (
	"bytes"
	"sort"
	"strings"

	"github.com/odvcencio/gotreesitter"
)

// In the GFM profile the grammar is the only reader of blocks. The grammar does
// not read every HTML block as CommonMark 4.6 defines it: it can read the lines
// of a "<pre>", "<script>" or "<div>" block as a paragraph, or end the block
// early, so that a "# h" line inside it is read as a heading. mdpp does not
// repair that reading in this profile. It finds the HTML blocks that the
// specification defines, with a line scan that builds no nodes, and reports
// each one for which the grammar's tree has no HTML block node over its lines.
//
// DiagHTMLBlockUnread is that report. Its range is the lines of the HTML block
// as the specification defines them. The tree at that range is not the
// structural reading of the source: a heading, task list item or comment that
// the tree shows there may be text of the HTML block, and a comment that the
// block holds is not an inline comment node.
//
// The scan reads top-level lines only. An HTML block that starts inside a block
// quote ("> <div>") is not found, and nothing is reported for it.
const DiagHTMLBlockUnread = "MDPP-PARSE-008"

// DiagBlockMisread reports a block that the grammar is known to read wrongly
// and that mdpp does not repair in the GFM profile. The tree at its range is not
// the structural reading of the source. Two shapes are found, by a line scan
// that builds no nodes:
//
//   - a fenced code block that still closes at an indented delimiter after
//     fence protection. The range covers the fence to its real end.
//   - a link reference definition on one line directly followed by a setext
//     underline ("===" or "---"), where the grammar reads one heading over both
//     lines. CommonMark takes the definition out first, so the underline is a
//     paragraph or a thematic break. The range is the two lines.
const DiagBlockMisread = "MDPP-PARSE-009"

// gfmHTMLBlock is an HTML block as CommonMark 4.6 defines it, found by a line
// scan: the lines [first, last] of the source lines, the byte range of those
// lines (with the line end of the last), and whether it ends at a closing
// marker (start conditions 1 to 5) and not at a blank line (6 and 7).
type gfmHTMLBlock struct {
	first, last int
	start, end  int
	closed      bool
}

// gfmHTMLBlocks scans the top-level lines of source for HTML blocks. It builds
// no nodes.
func gfmHTMLBlocks(lines []sourceLine) []gfmHTMLBlock {
	return scanMarkdownHTMLBlocks(lines, true)
}

// markdownHTMLBlockEnds indexes literal HTML by its opening and final lines.
func markdownHTMLBlockEnds(source []byte, lines []sourceLine) map[int]int {
	if !containsHTMLBlockStart(source) {
		return nil
	}
	ends := make(map[int]int)
	for _, block := range scanMarkdownHTMLBlocks(lines, false) {
		ends[block.first] = block.last
	}
	return ends
}

func scanMarkdownHTMLBlocks(lines []sourceLine, gfm bool) []gfmHTMLBlock {
	var out []gfmHTMLBlock
	var fenceMarker byte
	var fenceLength int
	atBlockStart := true
	for i := 0; i < len(lines); {
		line := lines[i].text
		wasFenced := fenceMarker != 0
		kind := ""
		fenced := updateMarkdownFence(line, &fenceMarker, &fenceLength)
		if !fenced {
			kind = htmlBlockStart(line, atBlockStart, gfm)
		}
		if kind == "" {
			atBlockStart = trimMarkdownSpace(line) == "" || wasFenced && fenceMarker == 0
			if !gfm && !fenced {
				fence, name, _ := splitContainerOpenLine(line)
				atBlockStart = atBlockStart || fence > 0 && (name != "" || trimMarkdownSpace(line[fence:]) == "")
			}
			i++
			continue
		}
		endLine := i
		closed := len(kind) > 6 && kind[:6] == "close:"
		if closed {
			closing := kind[6:]
			for endLine < len(lines) {
				if containsFold(lines[endLine].text, closing) {
					endLine++
					break
				}
				endLine++
			}
		} else {
			for endLine < len(lines) && trimMarkdownSpace(lines[endLine].text) != "" {
				endLine++
			}
		}
		if endLine == i {
			i++
			continue
		}
		out = append(out, gfmHTMLBlock{first: i, last: endLine - 1, start: lines[i].start, end: lines[endLine-1].next, closed: closed})
		i = endLine
		atBlockStart = true
		for i < len(lines) && trimMarkdownSpace(lines[i].text) == "" {
			i++
		}
	}
	return out
}

// gfmHTMLBlockHazards returns the diagnostics for the HTML blocks of source that
// root has no HTML block node over.
func gfmHTMLBlockHazards(source []byte, root *Node) []Diagnostic {
	if root == nil || !containsHTMLBlockStart(source) {
		return nil
	}
	var spans [][2]int
	walkNodes(root, func(n *Node, parent *Node, index int) bool {
		if n.Type == NodeHTMLBlock && n.Range.StartLine != 0 {
			spans = append(spans, [2]int{n.Range.StartByte, n.Range.EndByte})
		}
		return true
	})
	covered := func(start, end int) bool {
		for _, s := range spans {
			if s[0] <= start && end <= s[1] {
				return true
			}
		}
		return false
	}
	var out []Diagnostic
	lines := sourceLines(source)
	for _, block := range gfmHTMLBlocks(lines) {
		opening := lines[block.first].text
		_, tag := leadingColumns(opening)
		tagStart := block.start + len(opening) - len(tag)
		if !covered(tagStart, block.end) {
			out = append(out, Diagnostic{
				Code:     DiagHTMLBlockUnread,
				Severity: SeverityWarning,
				Message:  "HTML block not read as one block by the grammar; the tree here is not its structural reading",
				Range:    sourceRange(source, block.start, block.end),
			})
		}
	}
	return out
}

// gfmBlockMisreads returns the DiagBlockMisread diagnostics for source. root is
// the grammar's tree; the setext shape is reported only where the tree has a
// heading over the definition line.
func gfmBlockMisreads(source []byte, root *Node) []Diagnostic {
	var out []Diagnostic
	lines := sourceLines(source)
	report := func(start, end int, message string) {
		out = append(out, Diagnostic{Code: DiagBlockMisread, Severity: SeverityWarning, Message: message, Range: sourceRange(source, start, end)})
	}
	// Report a fence only when the resulting code node misses source that
	// belongs to it. Length-aware protection can repair the scanner's read.
	codeEnds := make(map[int]int)
	for _, node := range root.Find(NodeCodeBlock) {
		codeEnds[node.Range.StartByte] = node.Range.EndByte
	}
	reportFence := func(start, end int) {
		if codeEnds[start] < end {
			report(start, end, "fenced code block ends at an indented delimiter; the tree after it is not trusted")
		}
	}
	var fenceChar byte
	fenceLen, fenceStart, indentedClose := 0, 0, false
	for _, line := range lines {
		indent, rest := leadingColumns(line.text)
		if fenceLen == 0 {
			if indent <= 3 {
				if c, n := fenceRun(rest); n >= 3 && !(c == '`' && strings.IndexByte(rest[n:], '`') >= 0) {
					fenceChar, fenceLen, fenceStart, indentedClose = c, n, line.start, false
				}
			}
			continue
		}
		c, n := fenceRun(rest)
		if c != fenceChar || n < fenceLen || strings.TrimLeft(rest[n:], " \t") != "" {
			continue
		}
		if indent <= 3 {
			if indentedClose {
				reportFence(fenceStart, line.next)
			}
			fenceLen = 0
		} else {
			indentedClose = true
		}
	}
	if fenceLen != 0 && indentedClose {
		reportFence(fenceStart, len(source))
	}
	// A link reference definition directly followed by a setext underline.
	var headings [][2]int
	if root != nil {
		walkNodes(root, func(n *Node, parent *Node, index int) bool {
			if n.Type == NodeHeading && n.Range.StartLine != 0 {
				headings = append(headings, [2]int{n.Range.StartByte, n.Range.EndByte})
			}
			return true
		})
	}
	var fenceMarker byte
	var fenceLength int
	for i := 0; i+1 < len(lines); i++ {
		indent, rest := leadingColumns(lines[i].text)
		if updateMarkdownFence(lines[i].text, &fenceMarker, &fenceLength) || indent > 3 || !linkReferenceDefinitionLine(rest) || !isSetextUnderlineLine([]byte(lines[i+1].text)) {
			continue
		}
		for _, h := range headings {
			if h[0] <= lines[i].start && lines[i].start < h[1] {
				report(lines[i].start, lines[i+1].next, "link reference definition followed by a setext underline is read as a heading by the grammar; the tree here is not trusted")
				break
			}
		}
	}
	return out
}

// updateMarkdownFence advances a top-level code fence and reports whether
// the line belongs to it, including the opening and closing delimiters.
func updateMarkdownFence(line string, marker *byte, length *int) bool {
	inFence := *marker != 0
	indent, rest := leadingColumns(line)
	if indent > 3 {
		return inFence
	}
	c, n := fenceRun(rest)
	if n < 3 {
		return inFence
	}
	if !inFence {
		if c == '`' && strings.ContainsRune(rest[n:], '`') {
			return false
		}
		*marker, *length = c, n
		return true
	}
	if c == *marker && n >= *length && strings.TrimLeft(rest[n:], " \t") == "" {
		*marker, *length = 0, 0
	}
	return true
}

// leadingColumns returns the columns of indentation of a line (a tab counts to
// the next multiple of four) and the rest of the line.
func leadingColumns(line string) (int, string) {
	columns := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ':
			columns++
		case '\t':
			columns += 4 - columns%4
		default:
			return columns, line[i:]
		}
	}
	return columns, ""
}

// fenceRun returns the fence character and the length of the run of it at the
// start of s, or 0, 0.
func fenceRun(s string) (byte, int) {
	if s == "" || s[0] != '`' && s[0] != '~' {
		return 0, 0
	}
	n := 1
	for n < len(s) && s[n] == s[0] {
		n++
	}
	return s[0], n
}

// linkReferenceDefinitionLine reports whether s (a line without its
// indentation) is a one-line link reference definition: "[label]: destination".
func linkReferenceDefinitionLine(s string) bool {
	if !strings.HasPrefix(s, "[") {
		return false
	}
	end := strings.Index(s, "]:")
	if end < 2 || strings.ContainsAny(s[1:end], "[]") {
		return false
	}
	return strings.TrimLeft(s[end+2:], " \t") != ""
}

// gfmLowerSource returns the source that the grammar reads in the GFM profile,
// and the offsets in it of the two-byte insertions made (see
// remapLoweredRanges). The insertions are blank lines; a blank line changes no
// reading in CommonMark, and the grammar reads the document better with them:
//
//   - at the start of the document, when it begins with a "---" line, a block
//     and another "---" line. The grammar reads that as front matter, at the
//     first byte only, and hides the block (including its headings). GFM has
//     no front matter.
//   - after an HTML block that ends at a closing marker (a comment, "<?",
//     "<!x", CDATA, or "<pre>", "<script>", "<style>", "<textarea>") when the
//     next line is not blank, for a block that starts at the first column. The
//     grammar reads such a block at the start of a document as inline HTML
//     when a heading follows it directly.
//
// The grammar remains the only reader: nothing is built from the insertions.
func gfmLowerSource(source []byte) ([]byte, []int) {
	var at []int // offsets in source before which two bytes are inserted
	if bytes.HasPrefix(source, []byte("---\n")) && (bytes.Contains(source[3:], []byte("\n---\n")) || bytes.HasSuffix(source, []byte("\n---"))) {
		at = append(at, 0)
	}
	if containsHTMLBlockStart(source) {
		lines := sourceLines(source)
		for _, block := range gfmHTMLBlocks(lines) {
			if block.closed && lines[block.first].text != "" && lines[block.first].text[0] == '<' &&
				block.last+1 < len(lines) && trimMarkdownSpace(lines[block.last+1].text) != "" {
				at = append(at, lines[block.last].next)
			}
		}
	}
	if len(at) == 0 {
		return source, nil
	}
	out := make([]byte, 0, len(source)+2*len(at))
	inserts := make([]int, 0, len(at))
	prev := 0
	for _, pos := range at {
		out = append(out, source[prev:pos]...)
		inserts = append(inserts, len(out))
		out = append(out, '\n', '\n')
		prev = pos
	}
	out = append(out, source[prev:]...)
	return out, inserts
}

// containsHTMLBlockStart is a cheap test before the scan: an HTML block starts
// with "<" after at most three spaces.
func containsHTMLBlockStart(source []byte) bool {
	for i := 0; i < len(source); i++ {
		if source[i] == '<' {
			start := i
			for start > 0 && source[start-1] == ' ' {
				start--
			}
			if i-start <= 3 && (start == 0 || source[start-1] == '\n') {
				return true
			}
		}
	}
	return false
}

func containsFold(line, lowerNeedle string) bool {
	return len(lowerNeedle) > 0 && strings.Contains(strings.ToLower(line), lowerNeedle)
}

// The block scanner treats textarea as an ordinary HTML tag. Give raw
// textarea blocks its recognized script spelling without moving byte ranges.
func protectRawTextareaBlocks(source []byte, frontmatterEnd int, gfm bool) ([]byte, []gfmHTMLBlock) {
	body := source[frontmatterEnd:]
	if !containsHTMLBlockStart(body) {
		return source, nil
	}
	lines := sourceLines(body)
	blocks := scanMarkdownHTMLBlocks(lines, gfm)
	var protected []byte
	for i := range blocks {
		block := &blocks[i]
		line := lines[block.first]
		block.start += frontmatterEnd
		block.end += frontmatterEnd
		_, rest := leadingColumns(line.text)
		if textareaOpener(rest) {
			start := frontmatterEnd + line.start + len(line.text) - len(rest)
			protected = maskTextareaBlock(source, protected, start, block.end)
		}
	}
	if protected != nil {
		return protected, blocks
	}
	return source, blocks
}

// rawHTMLBeforeAlerts fills the gaps in the physical-line HTML scan using
// the block grammar. It is needed only when a raw tag follows a container
// prefix or enough indentation that the physical line could be indented code.
func rawHTMLBeforeAlerts(source []byte, lines []sourceLine, ends map[int]int, budget *parseBudget) map[int]int {
	needsTree := false
	for _, line := range lines {
		at := strings.IndexByte(line.text, '<')
		if at >= 0 && (at > 3 || trimMarkdownSpace(line.text[:at]) != "") && rawHTMLTag(line.text[at:]) != "" {
			needsTree = true
			break
		}
	}
	if !needsTree {
		return ends
	}
	tree, err := parsePooledWithBudget(blockLang(), nil, source, budget, 0)
	if tree != nil {
		defer tree.Release()
		budget.noteTreeStop(tree)
	}
	if err != nil || tree == nil || !budget.check() {
		return ends
	}
	bound := gotreesitter.Bind(tree)
	var visit func(*gotreesitter.Node)
	visit = func(node *gotreesitter.Node) {
		if node == nil || !budget.check() {
			return
		}
		start, end := int(node.StartByte()), int(node.EndByte())
		tag := ""
		if bound.NodeType(node) == "html_block" || node.IsError() {
			tag = rawHTMLTag(string(source[start:min(len(source), start+10)]))
		}
		if tag != "" && (bound.NodeType(node) == "html_block" || tag == "textarea") {
			if tag == "textarea" {
				if limit, nested := nestedTextareaLimit(source, node, bound); nested {
					end = limit
				}
			}
			closing := "</" + tag + ">"
			limit := asciiLower(string(source[start:end]))
			if closeAt := strings.Index(limit, closing); closeAt >= 0 {
				end = start + closeAt + len(closing)
			}
			first := sort.Search(len(lines), func(i int) bool { return lines[i].next > start })
			last := sort.Search(len(lines), func(i int) bool { return lines[i].start >= end }) - 1
			if last >= first {
				if ends == nil {
					ends = make(map[int]int)
				}
				ends[first] = max(ends[first], last)
			}
			return
		}
		for _, child := range node.Children() {
			visit(child)
		}
	}
	visit(bound.RootNode())
	return ends
}

func rawHTMLTag(text string) string {
	if len(text) == 0 || text[0] != '<' {
		return ""
	}
	for _, tag := range rawTextHTMLTags {
		end := 1 + len(tag)
		if len(text) >= end && strings.EqualFold(text[1:end], tag) && htmlTagBoundary(text, end) {
			return tag
		}
	}
	return ""
}

// The first syntax tree identifies which textarea openers own a block inside
// a list item or quote. Paragraph text and code spans cannot claim the repair.
func protectNestedTextareaBlocks(source []byte, tree *gotreesitter.BoundTree, budget *parseBudget) []byte {
	if !bytes.ContainsRune(source, '<') || !containsFold(string(source), "<textarea") {
		return source
	}
	var protected []byte
	var visit func(*gotreesitter.Node)
	visit = func(node *gotreesitter.Node) {
		if node == nil || !budget.check() {
			return
		}
		start := int(node.StartByte())
		kind := tree.NodeType(node)
		if (kind == "html_block" || node.IsError()) && textareaOpener(string(source[start:])) {
			if limit, nested := nestedTextareaLimit(source, node, tree); nested {
				protected = maskTextareaBlock(source, protected, start, limit)
				return
			}
		}
		for _, child := range node.Children() {
			visit(child)
		}
	}
	visit(tree.RootNode())
	if protected != nil {
		return protected
	}
	return source
}

func nestedTextareaLimit(source []byte, node *gotreesitter.Node, tree *gotreesitter.BoundTree) (int, bool) {
	limit, quoteDepth, nested := len(source), 0, false
	for parent := node.Parent(); parent != nil; parent = parent.Parent() {
		switch tree.NodeType(parent) {
		case "list_item":
			limit = min(limit, int(parent.EndByte()))
			nested = true
		case "block_quote":
			quoteDepth++
			nested = true
		}
	}
	if quoteDepth > 0 {
		limit = textareaQuoteEnd(source, int(node.StartByte()), limit, quoteDepth)
	}
	return limit, nested
}

func textareaQuoteEnd(source []byte, start, limit, quoteDepth int) int {
	for at := start; at < limit; {
		next := bytes.IndexByte(source[at:limit], '\n')
		if next < 0 {
			break
		}
		next += at + 1
		prefix := source[next:limit]
		for i := 0; i < quoteDepth; i++ {
			prefix = bytes.TrimLeft(prefix, " \t")
			if len(prefix) == 0 || prefix[0] != '>' {
				return next
			}
			prefix = prefix[1:]
		}
		at = next
	}
	return limit
}

const textareaOpenTag = "<textarea"

func textareaOpener(text string) bool {
	return len(text) >= len(textareaOpenTag) &&
		strings.EqualFold(text[:len(textareaOpenTag)], textareaOpenTag) && htmlTagBoundary(text, len(textareaOpenTag))
}

func maskTextareaBlock(source, protected []byte, start, limit int) []byte {
	bodyStart := start + len(textareaOpenTag)
	if bodyStart > limit {
		return protected
	}
	if protected == nil {
		protected = bytes.Clone(source)
	}
	copy(protected[start:], "<script  ")
	body := asciiLower(string(source[bodyStart:limit]))
	if end := strings.Index(body, "</textarea>"); end >= 0 {
		copy(protected[bodyStart+end:], "</script>  ")
		body = body[:end]
	}
	for at := 0; at < len(body); {
		i := strings.Index(body[at:], "</script>")
		if i < 0 {
			break
		}
		protected[bodyStart+at+i+3] = 'x'
		at += i + len("</script>")
	}
	return protected
}
