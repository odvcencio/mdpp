package mdpp

import (
	"strconv"
	"strings"
	"time"
)

// Heading represents a heading found in the document.
type Heading struct {
	Level int
	Text  string
	ID    string
}

// WordCount returns the number of words in the document's prose content,
// excluding code and diagram blocks.
func (d *Document) WordCount() int {
	if d.Root == nil {
		return 0
	}
	return countWords(d.Root)
}

// countWords recursively counts words in text nodes, skipping code and diagram blocks.
func countWords(n *Node) int {
	if n == nil {
		return 0
	}
	// Skip code and diagram blocks entirely.
	if n.Type == NodeCodeBlock || n.Type == NodeDiagram {
		return 0
	}
	// Count words in text node literals.
	if n.Type == NodeText {
		return len(strings.Fields(n.Literal))
	}
	count := 0
	for _, child := range n.Children {
		count += countWords(child)
	}
	return count
}

// ReadingTime estimates how long it takes to read the document at 200 words
// per minute. Returns a minimum of 1 minute if the document has any words.
func (d *Document) ReadingTime() time.Duration {
	wc := d.WordCount()
	if wc == 0 {
		return 0
	}
	minutes := wc / 200
	if minutes < 1 {
		minutes = 1
	}
	return time.Duration(minutes) * time.Minute
}

// Headings returns all headings in document order with their level, text,
// and a slugified ID.
func (d *Document) Headings() []Heading {
	if d.Root == nil {
		return nil
	}
	var headings []Heading
	collectHeadings(d.Root, &headings)
	return headings
}

// collectHeadings walks the AST and appends headings to the slice.
func collectHeadings(n *Node, out *[]Heading) {
	if n == nil {
		return
	}
	if n.Type == NodeHeading {
		*out = append(*out, headingFromNode(n))
	}
	for _, child := range n.Children {
		collectHeadings(child, out)
	}
}

func headingFromNode(n *Node) Heading {
	level, err := strconv.Atoi(n.Attrs["level"])
	if err != nil {
		level = 1
	}
	text := collectNodeText(n)
	return Heading{Level: level, Text: text, ID: slugify(text)}
}

// TableOfContents returns a table of contents derived from all headings
// in the document.
func (d *Document) TableOfContents() []TOCEntry {
	headings := d.Headings()
	if len(headings) == 0 {
		return nil
	}
	entries := make([]TOCEntry, len(headings))
	for i, h := range headings {
		entries[i] = TOCEntry{
			Level: h.Level,
			ID:    h.ID,
			Text:  h.Text,
		}
	}
	return entries
}

// extractFrontmatter parses YAML frontmatter from the document source.
// Frontmatter must be delimited by --- on its own line at the start
// of the document.
func (d *Document) extractFrontmatter() {
	d.extractFrontmatterCtx(nil)
}

// extractFrontmatterCtx is extractFrontmatter for a parse that reads the
// profile of ctx. The GFM profile has no front matter.
func (d *Document) extractFrontmatterCtx(ctx *parseCtx) {
	if d.Source == nil || !ctx.allowsFrontmatter() {
		return
	}
	block, err := ReadFrontmatter(d.Source, 0)
	if err != nil {
		end := min(len(d.Source), DefaultFrontmatterLimit)
		if block != nil {
			end = block.Closing.End
		}
		d.diagnostics = append(d.diagnostics, Diagnostic{
			Code:     DiagFrontmatter,
			Severity: SeverityWarning,
			Message:  err.Error(),
			Range:    sourceRange(d.Source, 0, end),
		})
		return
	}
	if block != nil && block.YAML.Start != block.YAML.End {
		d.frontmatterData = block.Values
		// Keep the frontmatter node's display literal compatible. YAML
		// values are decoded from the full span by ReadFrontmatter.
		end := block.YAML.End
		if d.Source[end-1] == '\n' {
			end--
		}
		d.attachFrontmatterNode(d.Source[block.YAML.Start:end], block.Closing.End)
	}
}

func (d *Document) attachFrontmatterNode(yamlBlock []byte, end int) {
	if d.Root == nil {
		return
	}
	fm := &Node{
		Type:    NodeFrontmatter,
		Literal: string(yamlBlock),
		Range:   sourceRange(d.Source, 0, end),
	}
	children := make([]*Node, 0, len(d.Root.Children)+1)
	children = append(children, fm)
	for _, child := range d.Root.Children {
		if child == nil || isFrontmatterParseArtifact(child, end) {
			continue
		}
		children = append(children, child)
	}
	d.Root.Children = children
}

func isFrontmatterParseArtifact(n *Node, end int) bool {
	if n.Range.EndByte > 0 && n.Range.EndByte <= end {
		return true
	}
	if n.Range.StartByte < end && strings.HasPrefix(strings.TrimSpace(collectNodeText(n)), "---") {
		return true
	}
	return false
}
