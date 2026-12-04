package mdpp

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// linkGFMText works on the text left after inline parsing and reference
// resolution. Existing links, image labels, HTML and code keep their grammar
// reading. A link covers the precise spelling in Document.Source.
func linkGFMText(doc *Document) {
	uncertain := doc.UncertifiedRanges()
	for _, span := range uncertain {
		if span.StartLine == 0 || span.StartByte < 0 || span.StartByte >= span.EndByte || span.EndByte > len(doc.Source) {
			return
		}
	}
	sort.Slice(uncertain, func(i, j int) bool { return uncertain[i].StartByte < uncertain[j].StartByte })
	merged := uncertain[:0]
	for _, span := range uncertain {
		if last := len(merged) - 1; last >= 0 && span.StartByte <= merged[last].EndByte {
			merged[last].EndByte = max(merged[last].EndByte, span.EndByte)
		} else {
			merged = append(merged, span)
		}
	}
	isCertified := func(span Range) bool {
		i := sort.Search(len(merged), func(i int) bool { return merged[i].EndByte > span.StartByte })
		return i == len(merged) || span.EndByte <= merged[i].StartByte
	}

	unregister := registerSourcePositions(doc.Source)
	defer unregister()
	walkNodes(doc.Root, func(n, _ *Node, _ int) bool {
		switch n.Type {
		case NodeLink, NodeImage, NodeCodeSpan, NodeCodeBlock, NodeHTMLInline, NodeHTMLBlock:
			return false
		}
		var children []*Node
		for i, child := range n.Children {
			if child.Type == NodeText && isCertified(child.Range) {
				if replacement := bareGFMLinks(doc.Source, child); replacement != nil {
					if children == nil {
						children = append([]*Node{}, n.Children[:i]...)
					}
					children = append(children, replacement...)
					continue
				}
			}
			if children != nil {
				children = append(children, child)
			}
		}
		if children != nil {
			n.Children = children
		}
		return true
	})
}

func bareGFMLinks(source []byte, node *Node) []*Node {
	r := node.Range
	if r.StartLine == 0 || r.StartByte < 0 || r.StartByte >= r.EndByte || r.EndByte > len(source) {
		return nil
	}
	raw := node.raw
	if raw == "" {
		raw = node.Literal
	}
	if raw != string(source[r.StartByte:r.EndByte]) || !strings.ContainsAny(raw, ".@") {
		return nil
	}
	var nodes []*Node
	last := 0
	emitText := func(a, b int) {
		if a < b {
			nodes = append(nodes, textNodeRange(raw[a:b], sourceRange(source, r.StartByte+a, r.StartByte+b)))
		}
	}
	for at := 0; at < len(raw); {
		if !gfmLinkBoundary(source[:r.StartByte+at]) {
			at++
			continue
		}
		tail := raw[at:]
		size, prefix := scanGFMWeb(tail)
		if size == 0 && (at == 0 || !gfmMailLocal(raw[at-1])) {
			size, prefix = scanGFMMail(tail)
		}
		if size == 0 {
			at++
			continue
		}
		emitText(last, at)
		end := at + size
		label := decodeMarkdownText(raw[at:end])
		span := sourceRange(source, r.StartByte+at, r.StartByte+end)
		nodes = append(nodes, &Node{
			Type: NodeLink, Range: span, Attrs: map[string]string{"href": prefix + label},
			Children: []*Node{{Type: NodeText, Literal: label, Range: span}},
		})
		last, at = end, end
	}
	if last == 0 {
		return nil
	}
	emitText(last, len(raw))
	return nodes
}

func gfmLinkBoundary(prefix []byte) bool {
	if len(prefix) == 0 {
		return true
	}
	last, _ := utf8.DecodeLastRune(prefix)
	return last == '*' || last == '_' || last == '~' || last == '(' || unicode.IsSpace(last)
}

func scanGFMWeb(text string) (size int, prefix string) {
	var domainStart int
	switch {
	case len(text) >= 8 && strings.EqualFold(text[:8], "https://"):
		domainStart = 8
	case len(text) >= 7 && strings.EqualFold(text[:7], "http://"):
		domainStart = 7
	case len(text) >= 6 && strings.EqualFold(text[:6], "ftp://"):
		domainStart = 6
	case len(text) >= 4 && strings.EqualFold(text[:4], "www."):
		prefix = "http://"
	default:
		return 0, ""
	}
	domainEnd := gfmDomainEnd(text, domainStart)
	if domainEnd == 0 {
		return 0, ""
	}
	domain := text[domainStart:domainEnd]
	lastDot := strings.LastIndexByte(domain, '.')
	lastTwo := strings.LastIndexByte(domain[:lastDot], '.') + 1
	if strings.ContainsRune(domain[lastTwo:], '_') {
		return 0, ""
	}
	opens, closes := 0, 0
	end := domainEnd
	for end < len(text) {
		b := text[end]
		if b <= ' ' || b == '<' {
			break
		}
		if b >= utf8.RuneSelf {
			r, _ := utf8.DecodeRuneInString(text[end:])
			if unicode.IsSpace(r) {
				break
			}
		}
		switch b {
		case '(':
			opens++
		case ')':
			closes++
		}
		end++
	}
	for end > domainEnd {
		last := text[end-1]
		switch {
		case strings.IndexByte("?!.,:*_~", last) >= 0:
			end--
		case last == ')' && closes > opens:
			end--
			closes--
		case last == ';':
			i := end - 2
			for i >= domainEnd && asciiAlphaNumeric(text[i]) {
				i--
			}
			if i >= domainEnd && i < end-2 && text[i] == '&' {
				end = i
				continue
			}
			return end, prefix
		default:
			return end, prefix
		}
	}
	return end, prefix
}

func scanGFMMail(text string) (size int, prefix string) {
	start := 0
	prefix = "mailto:"
	if len(text) >= 7 && strings.EqualFold(text[:7], "mailto:") {
		start, prefix = 7, ""
	} else if len(text) >= 5 && strings.EqualFold(text[:5], "xmpp:") {
		start, prefix = 5, ""
	}
	at := start
	for at < len(text) && gfmMailLocal(text[at]) {
		at++
	}
	if at == start || at == len(text) || text[at] != '@' {
		return 0, ""
	}
	end := gfmDomainEnd(text, at+1)
	if end == 0 || !asciiAlphaNumeric(text[end-1]) {
		return 0, ""
	}
	if end < len(text) && text[end] == '/' && start == 5 {
		domainEnd := end
		for next := end + 1; next < len(text) && (asciiAlphaNumeric(text[next]) || text[next] == '@' || text[next] == '.'); next++ {
			end = next + 1
		}
		for end > domainEnd && text[end-1] == '.' {
			end--
		}
	}
	return end, prefix
}

func gfmDomainEnd(text string, start int) int {
	end := start
	for end < len(text) && (asciiAlphaNumeric(text[end]) || strings.IndexByte(".-_", text[end]) >= 0) {
		end++
	}
	domain := strings.TrimRight(text[start:end], ".")
	if len(domain) == 0 || domain[0] == '.' || !strings.ContainsRune(domain, '.') || strings.Contains(domain, "..") {
		return 0
	}
	return start + len(domain)
}

func gfmMailLocal(b byte) bool {
	return asciiAlphaNumeric(b) || strings.IndexByte(".-_+", b) >= 0
}

func asciiAlphaNumeric(b byte) bool {
	return (b >= '0' && b <= '9') || (b|0x20 >= 'a' && b|0x20 <= 'z')
}
