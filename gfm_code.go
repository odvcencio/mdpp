package mdpp

import (
	"bytes"
	"strings"

	"github.com/odvcencio/gotreesitter"
)

// The block grammar may leave the four code columns in the node or consume
// them with a preceding container marker. Compute the first line's origin
// from that token, and remove continuation tokens before reading later lines.
func gfmIndentedCode(bt *gotreesitter.BoundTree, n *gotreesitter.Node, source []byte) string {
	raw := codeLiteralWithoutContinuation(bt, n, source)
	start := int(n.StartByte())
	lineStart := bytes.LastIndexByte(source[:start], '\n') + 1
	inLine := source[lineStart:start]
	column := displayColumns(string(inLine))
	indent := 4

	switch {
	case isTopLevelCode(bt, n):
		raw = string(source[lineStart:n.EndByte()])
		column = 0
	default:
		previous := precedingBlockMarker(n)
		if previous != nil {
			switch kind := bt.NodeType(previous); {
			case kind == "block_quote_marker":
				prefix := source[lineStart:previous.StartByte()]
				marker := bt.NodeText(previous)
				at := strings.IndexByte(marker, '>')
				if at >= 0 {
					base := displayColumns(string(prefix)+marker[:at+1]) + 1
					indent = max(0, base+4-column)
				}
			case strings.HasPrefix(kind, "list_marker"):
				marker := strings.TrimRight(bt.NodeText(previous), " \t")
				base := displayColumns(string(source[lineStart:previous.StartByte()])+marker) + 1
				indent = max(0, base+4-column)
				raw = strings.Repeat(" ", max(0, column-base-4)) + raw
			}
		}
	}

	var out strings.Builder
	out.Grow(len(raw))
	lastContent := 0
	for line := range strings.SplitAfterSeq(raw, "\n") {
		line = removeCodeColumns(line, column, indent)
		out.WriteString(line)
		if strings.Trim(line, " \t\n") != "" {
			lastContent = out.Len()
		}
		column = 0
		indent = 4
	}
	return out.String()[:lastContent]
}

func precedingBlockMarker(node *gotreesitter.Node) *gotreesitter.Node {
	previous := node.PrevSibling()
	if previous == nil || previous.StartPoint().Row != node.StartPoint().Row {
		return nil
	}
	return previous
}

func displayColumns(text string) int {
	column := 0
	for _, b := range text {
		if b == '\t' {
			column += 4 - column%4
		} else {
			column++
		}
	}
	return column
}

func removeCodeColumns(text string, column, count int) string {
	target := column + count
	at := 0
	for at < len(text) && column < target {
		switch text[at] {
		case ' ':
			column++
		case '\t':
			column += 4 - column%4
		default:
			return text[at:]
		}
		at++
	}
	if column > target {
		return strings.Repeat(" ", column-target) + text[at:]
	}
	return text[at:]
}
