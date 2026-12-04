package mdpp

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"

	"github.com/odvcencio/gotreesitter"
)

//go:generate go run ./internal/grammarcompile

//go:embed directive_attributes.bin
var directiveAttributeBlob []byte

var directiveAttributeLang = sync.OnceValue(func() *gotreesitter.Language {
	lang, _ := gotreesitter.LoadLanguage(directiveAttributeBlob)
	return lang
})

type directiveAttribute struct {
	kind       string
	key, value string
	span       ByteSpan // value without surrounding quotes, in the group
}

func readDirectiveAttributes(group string) ([]directiveAttribute, bool) {
	lang := directiveAttributeLang()
	if lang == nil || len(group) > maxGLRLineBytes {
		return nil, false
	}
	parser := gotreesitter.NewParser(lang)
	parser.SetTimeoutMicros(glrInlineTimeoutMicros)
	tree, err := parser.ParseStrict([]byte(group))
	if tree != nil {
		defer tree.Release()
	}
	if err != nil || tree == nil {
		return nil, false
	}
	root := tree.RootNode()
	if root == nil || root.HasErrorOrMissing() || int(root.EndByte()) != len(group) {
		return nil, false
	}
	var attrs []directiveAttribute
	for i := 0; i < root.NamedChildCount(); i++ {
		child := root.NamedChild(i)
		kind := child.Type(lang)
		start, end := int(child.StartByte()), int(child.EndByte())
		if kind == "identifier" || kind == "class" {
			attrs = append(attrs, directiveAttribute{kind: kind, value: group[start+1 : end]})
			continue
		}
		key := child.ChildByFieldName("key", lang)
		value := child.ChildByFieldName("value", lang)
		if key == nil || value == nil {
			return nil, false
		}
		start, end = int(value.StartByte()), int(value.EndByte())
		text := group[start:end]
		switch value.Type(lang) {
		case "double_quoted":
			decoded, err := strconv.Unquote(text)
			if err == nil {
				text = decoded
			} else {
				text = text[1 : len(text)-1]
			}
			start, end = start+1, end-1
		case "single_quoted":
			text = text[1 : len(text)-1]
			start, end = start+1, end-1
		}
		attrs = append(attrs, directiveAttribute{kind: kind, key: group[key.StartByte():key.EndByte()], value: text, span: ByteSpan{start, end}})
	}
	return attrs, true
}

// A quoted title can contain braces and a quoted attribute can contain a
// closing brace. Find the group without treating either as structural.
func directiveGroupSpan(info string) (ByteSpan, bool) {
	content := strings.TrimLeft(info, " \t")
	groupFrom := len(info) - len(content)
	if len(content) > 0 && content[0] == '"' {
		if titleEnd := directiveQuoteEnd(info, groupFrom); titleEnd > 0 {
			groupFrom = titleEnd
		}
	}
	open := strings.IndexByte(info[groupFrom:], '{')
	if open < 0 {
		return ByteSpan{}, false
	}
	open += groupFrom
	for i := open + 1; i < len(info); i++ {
		switch info[i] {
		case '"', '\'':
			end := directiveQuoteEnd(info, i)
			if end < 0 {
				return ByteSpan{open, len(info)}, false
			}
			i = end - 1
		case '}':
			return ByteSpan{open, i + 1}, true
		}
	}
	return ByteSpan{open, len(info)}, false
}

func directiveQuoteEnd(text string, start int) int {
	quote := text[start]
	for i := start + 1; i < len(text); i++ {
		if text[i] == quote {
			return i + 1
		}
		if text[i] == '\\' {
			i++
		}
	}
	return -1
}
