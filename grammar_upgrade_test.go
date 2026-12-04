package mdpp

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	"github.com/odvcencio/gotreesitter"
)

func TestUpgradedMarkdownGrammarIncrementalMatchesFresh(t *testing.T) {
	before := []byte("- [x] **alpha**\n  - nested\n\n| Key | Value |\n| --- | --- |\n| A | ~~old~~ |\n\n# End\n")
	after := bytes.Replace(before, []byte("alpha"), []byte("βeta"), 1)
	initial, old, err := ParseWithTree(before)
	if err != nil || old == nil {
		t.Fatalf("initial grammar tree = %v, %v", old != nil, err)
	}
	if !initial.StructureCertified() || old.RootNode().HasErrorOrMissing() || old.ParseStoppedEarly() {
		old.Release()
		t.Fatalf("initial grammar diagnostics = %v", initial.Diagnostics())
	}
	treeSource := old.RootNode().SExpr(blockLang())
	edit := gotreesitter.InputEdit{
		StartByte: 8, OldEndByte: 13, NewEndByte: 13,
		StartPoint: gotreesitter.Point{Column: 8}, OldEndPoint: gotreesitter.Point{Column: 13}, NewEndPoint: gotreesitter.Point{Column: 13},
	}
	incremental, tree, err := ParseIncremental(after, old, edit)
	if err != nil || tree == nil {
		t.Fatalf("incremental grammar tree = %v, %v", tree != nil, err)
	}
	defer tree.Release()
	fresh, control, err := ParseWithTree(after)
	if err != nil || control == nil {
		t.Fatalf("fresh grammar tree = %v, %v", control != nil, err)
	}
	defer control.Release()
	if tree.ParseStoppedEarly() || tree.RootNode().HasErrorOrMissing() ||
		tree.RootNode().SExpr(blockLang()) != control.RootNode().SExpr(blockLang()) {
		t.Fatalf("incremental CST differs from fresh CST; initial = %s", treeSource)
	}
	for _, kind := range []NodeType{NodeTaskListItem, NodeStrong, NodeTable, NodeStrikethrough, NodeHeading} {
		if len(incremental.Root.Find(kind)) == 0 {
			t.Errorf("incremental AST has no %v:\n%s", kind, fullNodeDump(incremental.Root))
		}
	}
	if fullNodeDump(incremental.Root) != fullNodeDump(fresh.Root) ||
		!reflect.DeepEqual(incremental.Diagnostics(), fresh.Diagnostics()) ||
		!reflect.DeepEqual(incremental.Outline(after), fresh.Outline(after)) {
		t.Fatal("incremental AST, diagnostics, or outline differ from fresh parse")
	}
}

func TestUpgradedMarkdownGrammarReportsAStoppedTree(t *testing.T) {
	for _, lang := range []*gotreesitter.Language{blockLang(), inlineLang()} {
		source := bytes.Repeat([]byte("*emphasis* and a [link](https://example.org)\n"), 200)
		parser := gotreesitter.NewParser(lang)
		parser.SetProgressCallback(func(gotreesitter.ParseState) bool { return true })
		tree, err := parser.Parse(source)
		if err != nil || tree == nil {
			t.Fatalf("cancelled grammar parse = %v, %v", tree != nil, err)
		}
		budget := newParseBudget(context.Background(), len(source), ParseOptions{})
		budget.noteTreeStop(tree)
		tree.Release()
		if budget.hit != "context cancellation" {
			t.Fatalf("stopped grammar budget status = %q", budget.hit)
		}
		if doc := budgetFallback(source, budget); doc.StructureCertified() || !bytes.Equal(doc.Source, source) {
			t.Fatal("stop fallback lost source or certified partial structure")
		}
	}
}
