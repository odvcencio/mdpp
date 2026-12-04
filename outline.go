package mdpp

import (
	"bytes"
	"strconv"
)

// OutlineEntry describes a heading and its location in the original input.
// HeadingSpan covers the heading syntax. Body and Section include whole
// source lines and are available when Editable is true. A section includes
// its lower-level subsections and ends at the next peer or ancestor heading.
type OutlineEntry struct {
	Heading
	Container      NodeType
	HeadingSpan    ByteSpan
	HasHeadingSpan bool
	Body           ByteSpan
	Section        ByteSpan
	Editable       bool
}

type outlineHeading struct {
	Heading
	node      *Node
	container *Node
}

// Outline returns headings in document order with unique document-wide IDs.
// It reserves literal slugs before assigning suffixes, so "A", "A", and
// "A-2" get a, a-3, and a-2. Top-level sections in a certified parse
// expose edit spans. Nested headings expose navigation spans when available.
// Pass the same original bytes given to Parse to enable source mapping.
func (d *Document) Outline(original []byte) []OutlineEntry {
	if d == nil || d.Root == nil {
		return nil
	}
	headings := uniqueOutlineHeadings(d.Root)
	if len(headings) == 0 {
		return nil
	}
	m, mapped := d.OriginalSourceMap(original)
	certified := mapped && d.StructureCertified()
	outline := make([]OutlineEntry, len(headings))
	// Scan backwards so ends[level] is the next top-level heading of that
	// level or higher, or EOF when no such heading remains.
	var ends [7]int
	for i := range ends {
		ends[i] = len(original)
	}
	for i := len(headings) - 1; i >= 0; i-- {
		h := headings[i]
		entry := &outline[i]
		entry.Heading = h.Heading
		if h.container != nil {
			entry.Container = h.container.Type
		}
		entry.HeadingSpan, entry.HasHeadingSpan = m.Span(h.node.Range)
		if h.container != d.Root || h.Level < 1 || h.Level > 6 {
			continue
		}
		if !entry.HasHeadingSpan {
			certified = false
			continue
		}
		start := h.node.Range.StartByte
		if start > 0 {
			start = bytes.LastIndexByte(d.Source[:start], '\n') + 1
		}
		body := h.node.Range.EndByte
		if body > 0 && body < len(d.Source) && d.Source[body-1] != '\n' {
			if next := bytes.IndexByte(d.Source[body:], '\n'); next >= 0 {
				body += next + 1
			}
		}
		start, body = m.offset(start), m.offset(body)
		end := ends[h.Level]
		if certified && start <= body && body <= end {
			entry.Section = ByteSpan{start, end}
			entry.Body = ByteSpan{body, end}
			entry.Editable = true
		}
		for level := h.Level; level <= 6; level++ {
			ends[level] = start
		}
	}
	if !certified {
		for i := range outline {
			outline[i].Section = ByteSpan{}
			outline[i].Body = ByteSpan{}
			outline[i].Editable = false
		}
	}
	return outline
}

func uniqueOutlineHeadings(root *Node) []outlineHeading {
	var headings []outlineHeading
	reserved := make(map[string]bool)
	walkNodes(root, func(n, parent *Node, _ int) bool {
		if n.Type == NodeHeading {
			h := headingFromNode(n)
			reserved[h.ID] = true
			headings = append(headings, outlineHeading{h, n, parent})
		}
		return true
	})
	used := make(map[string]bool)
	nextSuffix := make(map[string]int)
	for i := range headings {
		h := &headings[i]
		if h.ID != "" && !used[h.ID] {
			used[h.ID] = true
			continue
		}
		base := h.ID
		if base == "" {
			base = "section"
			if !used[base] && !reserved[base] {
				h.ID = base
				used[base] = true
				continue
			}
		}
		for suffix := max(2, nextSuffix[base]); ; suffix++ {
			id := base + "-" + strconv.Itoa(suffix)
			if !used[id] && !reserved[id] {
				h.ID = id
				used[id] = true
				nextSuffix[base] = suffix + 1
				break
			}
		}
	}
	return headings
}
