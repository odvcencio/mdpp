package mdpp

import (
	"bytes"
	"strings"

	"github.com/odvcencio/gotreesitter"
)

// protectMarkdownFenceContent stops the block scanner from taking indented
// delimiter runs as closing fences. Replacements keep byte offsets and
// lines intact. Conversion takes the code content from the original source.
func protectMarkdownFenceContent(source []byte, frontmatterEnd int) []byte {
	if !bytes.Contains(source, []byte("```")) && !bytes.Contains(source, []byte("~~~")) {
		return source
	}
	body := source[frontmatterEnd:]
	lines := sourceLines(body)
	var htmlBlocks []gfmHTMLBlock
	if containsHTMLBlockStart(body) {
		htmlBlocks = gfmHTMLBlocks(lines)
	}
	var protected []byte
	var marker byte
	n, openingIndent := 0, 0
	for i, line := range lines {
		for len(htmlBlocks) > 0 && htmlBlocks[0].last < i {
			htmlBlocks = htmlBlocks[1:]
		}
		indent, text := leadingColumns(line.text)
		char, count := fenceRun(text)
		if n == 0 {
			if len(htmlBlocks) > 0 && htmlBlocks[0].first <= i {
				continue
			}
			if indent <= 3 && count >= 3 && (char != '`' || !strings.ContainsRune(text[count:], '`')) {
				marker, n, openingIndent = char, count, indent
			}
			continue
		}
		if char != marker || count < n || strings.Trim(text[count:], " \t") != "" {
			continue
		}
		if indent <= 3 {
			n = 0
			continue
		}
		// A column-zero opener belongs to the document. An indented opener
		// may belong to a surrounding list, whose indentation is relative.
		if openingIndent != 0 {
			continue
		}
		if protected == nil {
			protected = bytes.Clone(source)
		}
		offset := frontmatterEnd + line.start + len(line.text) - len(text)
		for j := offset; j < offset+count; j++ {
			protected[j] = 'x'
		}
	}
	if protected == nil {
		return source
	}
	return protected
}

// The scanner emits container prefixes as CST children, including the
// indentation before a closing fence. They are outside the code literal.
func codeLiteralWithoutContinuation(bt *gotreesitter.BoundTree, content *gotreesitter.Node, source []byte) string {
	start, end := content.StartByte(), content.EndByte()
	cursor := start
	var out strings.Builder
	for i := 0; i < content.ChildCount(); i++ {
		child := content.Child(i)
		if bt.NodeType(child) != "block_continuation" || child.StartByte() == child.EndByte() ||
			child.StartByte() < cursor || child.EndByte() > end {
			continue
		}
		out.Write(source[cursor:child.StartByte()])
		cursor = child.EndByte()
	}
	if cursor == start {
		return string(source[start:end])
	}
	out.Write(source[cursor:end])
	return out.String()
}

func dedentFencedCode(text string, columns int) string {
	if columns == 0 {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	for line := range strings.SplitAfterSeq(text, "\n") {
		offset := 0
		for offset < min(columns, len(line)) && line[offset] == ' ' {
			offset++
		}
		if offset < columns && offset < len(line) && line[offset] == '\t' {
			out.WriteString("    "[:4-columns])
			offset++
		}
		out.WriteString(line[offset:])
	}
	return out.String()
}

// The inline grammar can leave source indentation after a line break
// in the text. Whitespace inside code spans stays literal.
func trimContinuationIndent(n *Node) {
	for i := 1; i < len(n.Children); i++ {
		child := n.Children[i]
		prev := n.Children[i-1].Type
		if child.Type != NodeText || (prev != NodeHardBreak && prev != NodeSoftBreak) {
			continue
		}
		raw := child.raw
		if raw == "" {
			raw = child.Literal
		}
		text := strings.TrimLeft(raw, " \t")
		if len(text) != len(raw) {
			n.Children[i] = textNodeRange(text, textSliceRange(child.Range, raw, len(raw)-len(text), len(raw)))
		}
	}
}
