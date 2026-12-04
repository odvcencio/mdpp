package mdpp

import (
	"strings"
	"unicode/utf8"
)

type inlineAtom struct {
	end  int
	node *Node
}

type gfmBracket struct {
	start int
	label int
	image bool
}

// Resolve brackets before matching emphasis. A successful link becomes an
// indivisible inline atom. Its own label is formatted separately, so a
// delimiter inside the label cannot match one outside the link.
func parseGFMBracketInlines(text string, source []byte, base int, ctx *parseCtx) ([]*Node, bool) {
	if len(text) > 8*maxInlineParseChunk || !strings.ContainsAny(text, "[<") ||
		strings.ContainsRune(text, '~') || strings.Contains(text, "  \n") || strings.Contains(text, "\\\n") {
		return nil, false
	}
	scan := commentScan{text: text}
	scan.indexBackticks()
	atoms := make(map[int]inlineAtom)
	var brackets []gfmBracket
	lastLink := -1
	haveMarkup := false
	span := func(start, end int) Range { return inlineSpanRange(source, base, start, end) }
	for at := 0; at < len(text); {
		switch text[at] {
		case '\\':
			if at+1 < len(text) && isASCIIPunct(text[at+1]) {
				atoms[at] = inlineAtom{at + 2, textNodeRange(text[at:at+2], span(at, at+2))}
				at += 2
				continue
			}
		case '`':
			content := backtickRunEnd(text, at)
			if close := scan.nextRun(content-at, content); close >= 0 {
				end := close + content - at
				atoms[at] = inlineAtom{end, &Node{Type: NodeCodeSpan, Literal: normalizeCodeSpan(text[content:close]), Range: span(at, end)}}
				at = end
			} else {
				at = content
			}
			continue
		case '<':
			end := scan.commentEnd(at)
			if end < 0 {
				end = scan.otherHTMLEnd(at)
			}
			if end >= 0 {
				raw := text[at:end]
				node := &Node{Type: NodeHTMLInline, Literal: raw, Range: span(at, end)}
				if inlineAutolinkRe.MatchString(raw) || inlineEmailRe.MatchString(raw) {
					label := raw[1 : len(raw)-1]
					href := label
					if inlineEmailRe.MatchString(raw) {
						href = "mailto:" + label
					}
					lastLink = at
					node = &Node{Type: NodeLink, Range: span(at, end), Attrs: map[string]string{"href": href},
						Children: []*Node{{Type: NodeText, Literal: label, Range: span(at+1, end-1)}}}
				}
				atoms[at] = inlineAtom{end, node}
				haveMarkup = true
				at = end
				continue
			}
		case '!':
			if at+1 < len(text) && text[at+1] == '[' {
				brackets = append(brackets, gfmBracket{at, at + 2, true})
				at += 2
				continue
			}
		case '[':
			brackets = append(brackets, gfmBracket{at, at + 1, false})
		case ']':
			if len(brackets) == 0 {
				break
			}
			open := brackets[len(brackets)-1]
			brackets = brackets[:len(brackets)-1]
			if !open.image && open.start < lastLink {
				break
			}
			def, end, resolved, ok := gfmBracketDestination(&scan, open, at, ctx.inlineRefs)
			if !ok {
				break
			}
			if ctx.budget != nil && !ctx.budget.reserveParserWork(at-open.label) {
				return nil, false
			}
			labelAtoms := make(map[int]inlineAtom)
			for pos := open.label; pos < at; {
				if atom, ok := atoms[pos]; ok {
					labelAtoms[pos-open.label] = inlineAtom{atom.end - open.label, atom.node}
					pos = atom.end
				} else {
					pos++
				}
			}
			children := assembleInlineDelimiterRuns(text[open.label:at], source, addBaseOffset(base, open.label), labelAtoms)
			attrs := make(map[string]string)
			node := &Node{Type: NodeLink, Children: children, Attrs: attrs, Range: span(open.start, end)}
			if open.image {
				node.Type, node.Children = NodeImage, nil
				attrs["src"], attrs["alt"] = def.href, flattenImageAlt(children)
			} else {
				lastLink = open.start
				attrs["href"] = def.href
			}
			if def.title != "" {
				attrs["title"] = def.title
			}
			if resolved != "" {
				attrs["resolved-ref"] = resolved
			}
			atoms[open.start] = inlineAtom{end, node}
			haveMarkup = true
			at = end
			continue
		}
		at++
	}
	if !haveMarkup {
		// The regular reader still publishes its diagnostics when a span had
		// no valid link or tag to establish the precedence boundary.
		return nil, false
	}
	return splitTextNewlines(assembleInlineDelimiterRuns(text, source, base, atoms)), true
}

func gfmBracketDestination(scan *commentScan, open gfmBracket, close int, refs map[string]linkRefDef) (linkRefDef, int, string, bool) {
	text := scan.text
	next := close + 1
	if next < len(text) && text[next] == '(' {
		if end := scan.linkTailEnd(next + 1); end >= 0 {
			if href, title, parsedEnd, ok := parseBracketDestination(text, next); ok && parsedEnd == end {
				return linkRefDef{href: href, title: title}, end, "", true
			}
		}
	}

	label := text[open.label:close]
	shortcut := true
	end := next
	if next < len(text) && text[next] == '[' {
		if refEnd := gfmReferenceEnd(text, next); refEnd >= 0 {
			end = refEnd
			if refEnd > next+2 {
				label = text[next+1 : refEnd-1]
				shortcut = false
			}
		}
	}
	// Shortcut and collapsed labels cannot contain unescaped brackets.
	if shortcut && gfmReferenceEnd(text, open.label-1) != next {
		return linkRefDef{}, 0, "", false
	}
	normalized := NormalizeLinkLabel(label)
	if normalized == "" {
		return linkRefDef{}, 0, "", false
	}
	def, ok := refs[normalized]
	return def, end, normalized, ok
}

func gfmReferenceEnd(text string, open int) int {
	const maxLabel = 999
	for i, count := open+1, 0; i < len(text) && count <= maxLabel; count++ {
		switch text[i] {
		case '\\':
			if i+1 < len(text) && isASCIIPunct(text[i+1]) {
				i++
				count++
			}
		case '[':
			return -1
		case ']':
			return i + 1
		}
		_, width := utf8.DecodeRuneInString(text[i:])
		i += width
	}
	return -1
}
