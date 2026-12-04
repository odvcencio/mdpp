package mdpp

// ParseProfile selects the dialect that a parse reads.
//
// The zero value, ProfileMarkdownPlus, is Markdown++: CommonMark with the GFM
// extensions and every Markdown++ extension. Other profiles read the same
// source as a narrower dialect. A parse reads one profile throughout; a
// Document reports it with Document.Profile.
type ParseProfile int

const (
	// ProfileMarkdownPlus reads Markdown++, the default.
	ProfileMarkdownPlus ParseProfile = iota
	// ProfileGFM reads the source as GitHub-flavoured Markdown (the GFM
	// specification 0.29-gfm: CommonMark 0.31.2 plus tables, task list items,
	// strikethrough, autolinks and, at render time, the tag filter). Every
	// Markdown++ extension is off, unless GFM has the construct:
	//
	//   - components and expressions: an uppercase or mixed-case tag is HTML
	//     and "{x}" is text;
	//   - container directives: ":::note" is text;
	//   - admonitions and alerts: "> [!NOTE]" is a block quote and its
	//     continuation lines follow the lazy continuation rule;
	//   - the merge of lists that a paragraph interrupts: they stay two lists;
	//   - front matter: a leading "---" is a thematic break or a setext
	//     underline, and no YAML is read;
	//   - table of contents ("[[toc]]"), embeds ("[[embed:url]]"), diagrams
	//     (a fence keeps its code block), slides, math ("$x$", "$$"),
	//     footnotes ("[^1]: x" is a link reference definition), definition
	//     lists, superscript ("^x^"), emoji shortcodes, and the "highlights="
	//     fence attribute;
	//   - a single tilde pair ("~x~") is strikethrough, as in GFM, not
	//     subscript.
	//
	// Task list items, tables, strikethrough and reference links stay.
	// Bare URLs and email addresses in prose become links. Table output fits
	// the header width, and trusted raw HTML uses GFM's tag filter.
	// Ranges, diagnostics and budgets behave as in the default profile.
	ProfileGFM
)

// String returns the profile name used by the command-line tool.
func (p ParseProfile) String() string {
	switch p {
	case ProfileMarkdownPlus:
		return "markdown++"
	case ProfileGFM:
		return "gfm"
	}
	return "unknown"
}

// ParseProfileByName returns the profile that has name ("markdown++", "mdpp"
// or "gfm"), and false for any other name.
func ParseProfileByName(name string) (ParseProfile, bool) {
	switch name {
	case "markdown++", "mdpp", "default", "":
		return ProfileMarkdownPlus, true
	case "gfm":
		return ProfileGFM, true
	}
	return ProfileMarkdownPlus, false
}

// shortcutObserver is set only by tests. It sees every consultation of the
// shortcut switch: the name of the entry and the answer.
var shortcutObserver func(entry string, allowed bool)

// shortcut is the one switch for the shortcut readers. A shortcut reader builds
// block nodes without the grammar (the fast block path and the readers for
// block quotes, containers, indented documents, reference
// definitions, HTML blocks, leading thematic breaks and the heading-split
// chunking). Every such entry asks this method first, with its own name, and
// returns without reading when the answer is false.
//
// The default profile keeps its shortcuts, for speed. The GFM profile reads
// every block through the grammar only, so that a tool which reads headings,
// task list items and comments from a document never meets a node that a
// shortcut built. TestEveryShortcutEntryConsultsTheSwitch lists the entries and
// fails when a new one does not call this method.
func (c *parseCtx) shortcut(entry string) bool {
	allowed := !c.gfm()
	if shortcutObserver != nil {
		shortcutObserver(entry, allowed)
	}
	return allowed
}

// gfm reports whether the parse reads the GFM profile. It is safe on a nil
// context, which reads the default profile.
func (c *parseCtx) gfm() bool {
	return c != nil && c.profile == ProfileGFM
}

func (c *parseCtx) allowsFrontmatter() bool {
	return c == nil || !c.inFragment && !c.gfm()
}
