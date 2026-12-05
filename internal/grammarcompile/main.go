// Command grammarcompile builds the Markdown++ directive attribute grammar.
package main

import (
	"log"
	"os"

	"github.com/odvcencio/gotreesitter/grammargen"
)

func main() {
	grammar := grammargen.NewGrammar("mdpp_directive_attributes")
	space := grammargen.Sym("_space")
	item := grammargen.Choice(
		grammargen.Sym("identifier"),
		grammargen.Sym("class"),
		grammargen.Sym("attribute"),
	)
	grammar.Define("attribute_group", grammargen.Seq(
		grammargen.Str("{"),
		grammargen.Optional(space),
		grammargen.Optional(grammargen.Seq(
			item,
			grammargen.Repeat(grammargen.Seq(space, item)),
			grammargen.Optional(space),
		)),
		grammargen.Str("}"),
	))
	grammar.Define("_space", grammargen.Token(grammargen.Pat(`[ \t]+`)))
	grammar.Define("identifier", grammargen.Token(grammargen.Pat(`#[^ \t\r\n{}"'=]+`)))
	grammar.Define("class", grammargen.Token(grammargen.Pat(`\.[^ \t\r\n{}"'=]+`)))
	grammar.Define("attribute", grammargen.Seq(
		grammargen.Field("key", grammargen.Sym("key")),
		grammargen.Optional(space),
		grammargen.Str("="),
		grammargen.Optional(space),
		grammargen.Field("value", grammargen.Choice(
			grammargen.Sym("bare"),
			grammargen.Sym("double_quoted"),
			grammargen.Sym("single_quoted"),
		)),
	))
	grammar.Define("key", grammargen.Token(grammargen.Pat(`[A-Za-z0-9_-]+`)))
	grammar.Define("bare", grammargen.Token(grammargen.Pat(`[^ \t\r\n{}"']+`)))
	grammar.Define("double_quoted", grammargen.Token(grammargen.Pat(`"([^"\\\r\n]|\\[^\r\n])*"`)))
	grammar.Define("single_quoted", grammargen.Token(grammargen.Pat(`'([^'\\\r\n]|\\[^\r\n])*'`)))

	blob, err := grammargen.Generate(grammar)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("directive_attributes.bin", blob, 0o644); err != nil {
		log.Fatal(err)
	}
}
