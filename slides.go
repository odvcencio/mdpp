package mdpp

import (
	"bytes"
	"strings"
)

// SplitSlides groups the document body into slides at unindented, top-level
// `---` thematic breaks. Deck frontmatter remains a document-level sibling.
// A leading YAML fence with valid frontmatter becomes Attrs["frontmatter"] on
// its slide. Each slide's range covers its source between separators.
//
// SplitSlides mutates and returns doc. Repeating it on the same document is
// safe. Call it on an owned document before sharing it between readers.
func SplitSlides(doc *Document) *Document {
	if doc != nil && doc.Root != nil && doc.Root.Type == NodeDocument && !documentHasSlides(doc.Root) {
		processSlides(doc)
	}
	return doc
}

// Slides returns the top-level slides, splitting the document in place on
// first use. See SplitSlides for the separator and metadata rules.
func (d *Document) Slides() []*Node {
	if d == nil || d.Root == nil {
		return nil
	}
	SplitSlides(d)
	var slides []*Node
	for _, child := range d.Root.Children {
		if child != nil && child.Type == NodeSlide {
			slides = append(slides, child)
		}
	}
	return slides
}

func documentHasSlides(root *Node) bool {
	for _, child := range root.Children {
		if child != nil && child.Type == NodeSlide {
			return true
		}
	}
	return false
}

func processSlides(doc *Document) {
	source := doc.Source
	unregister := registerSourcePositions(source)
	defer unregister()
	var children []*Node
	start := 0
	lead := 0
	for lead < len(doc.Root.Children) {
		child := doc.Root.Children[lead]
		if child == nil || child.Type != NodeFrontmatter {
			break
		}
		children = append(children, child)
		start = child.Range.EndByte
		if start < len(source) && source[start] == '\n' {
			start++
		}
		lead++
	}

	slide := &Node{Type: NodeSlide}
	for _, child := range doc.Root.Children[lead:] {
		if end, ok := slideSeparatorEnd(source, child); ok {
			children = append(children, finalizeSlide(slide, sourceRange(source, start, child.Range.StartByte)))
			start = end
			slide = &Node{Type: NodeSlide}
			continue
		}
		slide.Children = append(slide.Children, child)
	}
	// Always emit the final slide, including an intentional blank one.
	doc.Root.Children = append(children, finalizeSlide(slide, sourceRange(source, start, len(source))))
}

func slideSeparatorEnd(source []byte, node *Node) (int, bool) {
	if node == nil || node.Type != NodeThematicBreak {
		return 0, false
	}
	if source == nil {
		return 0, true // A caller-built AST has no original marker spelling.
	}
	start := node.Range.StartByte
	if start < 0 || start >= len(source) || start > 0 && source[start-1] != '\n' {
		return 0, false
	}
	lineEnd := bytes.IndexByte(source[start:], '\n')
	if lineEnd < 0 {
		lineEnd = len(source) - start
	}
	lineEnd += start
	if !bytes.Equal(bytes.TrimRight(source[start:lineEnd], " \t"), []byte("---")) {
		return 0, false
	}
	return min(lineEnd+1, len(source)), true
}

func isSlideYAML(node *Node) bool {
	if node == nil || node.Type != NodeCodeBlock || len(node.Literal) > DefaultFrontmatterLimit {
		return false
	}
	lang := strings.ToLower(strings.TrimSpace(node.Attr("language")))
	return lang == "yaml" || lang == "yml"
}

func finalizeSlide(slide *Node, span Range) *Node {
	slide.Range = span
	if len(slide.Children) != 0 && isSlideYAML(slide.Children[0]) {
		first := slide.Children[0]
		if _, _, err := decodeFrontmatter([]byte(first.Literal)); err == nil {
			slide.Attrs = map[string]string{"frontmatter": first.Literal}
			slide.Children = slide.Children[1:]
		}
	}
	return slide
}
