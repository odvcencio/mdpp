package lsp

import (
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/mdpp"
)

func TestApplyChangesMatchesFreshWithUTF16Positions(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n", "\r"} {
		original := "# 😀 hello" + eol + eol + "- [ ] task" + eol + eol + "# Last"
		store := NewDocumentStore()
		open := store.Open(TextDocumentItem{URI: "file:///outline.md", Version: 1, Text: original})
		t.Cleanup(func() { store.Close(open.URI) })
		changes := []TextDocumentContentChangeEvent{
			{Range: &Range{Start: Position{Line: 0, Character: 5}, End: Position{Line: 0, Character: 10}}, Text: "worldwide"},
			{Range: &Range{Start: Position{Line: 2, Character: 3}, End: Position{Line: 2, Character: 4}}, Text: "x"},
		}
		if err := open.ApplyChanges(2, changes); err != nil {
			t.Fatal(err)
		}
		want := "# 😀 worldwide" + eol + eol + "- [x] task" + eol + eol + "# Last"
		if string(open.Source) != want {
			t.Fatalf("source = %q, want %q", open.Source, want)
		}
		fresh := mdpp.MustParse([]byte(want))
		if !reflect.DeepEqual(open.Document.Outline(open.Source), fresh.Outline(open.Source)) ||
			!reflect.DeepEqual(open.Document.Diagnostics(), fresh.Diagnostics()) {
			t.Fatal("incremental outline or diagnostics differ from fresh parse")
		}
	}
}

func TestHeadingNavigationUsesOriginalUTF16Positions(t *testing.T) {
	const uri DocumentURI = "file:///heading.md"
	source := "Intro\r\n\r\n# 😀 Café\r\n\r\n[Go](#café)\r\n"
	server := NewServer()
	open := server.store.Open(TextDocumentItem{URI: uri, Version: 1, Text: source})
	t.Cleanup(func() { server.store.Close(uri) })
	target := TextDocumentIdentifier{URI: uri}
	defs, err := server.definition(DefinitionParams{TextDocument: target, Position: Position{Line: 4, Character: 7}})
	if err != nil || len(defs) != 1 || defs[0].Range.Start != (Position{Line: 2, Character: 0}) {
		t.Fatalf("definition = %+v, %v", defs, err)
	}
	selection, err := server.prepareRename(TextDocumentPositionParams{TextDocument: target, Position: Position{Line: 2, Character: 6}})
	want := Range{Start: Position{Line: 2, Character: 2}, End: Position{Line: 2, Character: 9}}
	if err != nil || selection == nil || *selection != want {
		t.Fatalf("rename selection = %+v, %v, want %+v", selection, err, want)
	}
	tokens := collectSemanticTokens(open.Document, open.Index, nil)
	for _, token := range tokens {
		if token.tokenType == tokenHeading {
			if found := open.Index.OffsetToPosition(token.start); found != want.Start ||
				open.Index.OffsetToPosition(token.end) != want.End {
				t.Errorf("heading token at %+v..%+v, want %+v", found, open.Index.OffsetToPosition(token.end), want)
			}
			return
		}
	}
	t.Fatal("missing heading token")
}

func TestGFMOpenSaveAndEditKeepOneProfile(t *testing.T) {
	server := NewServer()
	const uri DocumentURI = "file:///profile.md"
	open := server.store.OpenAsync(TextDocumentItem{
		URI: uri, Version: 1, LanguageID: "gfm", Text: "[from open][ref]\n\n[ref]: /open\n",
	}, nil)
	t.Cleanup(func() { server.store.Close(uri) })
	if err := open.ApplyChanges(1, []TextDocumentContentChangeEvent{{Text: "[from save][ref]\n\n[ref]: /save\n"}}); err != nil {
		t.Fatal(err)
	}
	open.Wait()
	if err := open.ApplyChanges(2, []TextDocumentContentChangeEvent{
		{Range: &Range{Start: Position{Line: 2, Character: 7}, End: Position{Line: 2, Character: 12}}, Text: "/edit"},
	}); err != nil {
		t.Fatal(err)
	}
	preview, err := server.renderPreview(RenderPreviewParams{URI: uri})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Version != 2 || !strings.Contains(preview.HTML, `href="/edit">from save</a>`) || open.Document.Profile() != mdpp.ProfileGFM {
		t.Fatalf("preview used a stale snapshot or lost its dialect: %+v", preview)
	}
}

func TestGFMEditorFormattingAndCompletions(t *testing.T) {
	server := NewServer()
	const uri DocumentURI = "file:///format-gfm.md"
	server.store.Open(TextDocumentItem{URI: uri, Version: 1, LanguageID: "gfm", Text: "---\ntitle: read me\n---\n\n:::no\n"})
	t.Cleanup(func() { server.store.Close(uri) })
	target := TextDocumentIdentifier{URI: uri}
	edits, err := server.formatting(DocumentFormattingParams{TextDocument: target})
	if err != nil || len(edits) != 1 || !strings.Contains(edits[0].NewText, "## title: read me") {
		t.Fatalf("GFM formatting = %+v, %v", edits, err)
	}
	items, err := server.completion(CompletionParams{TextDocument: target, Position: Position{Line: 4, Character: 5}})
	if err != nil || len(items.Items) != 0 {
		t.Fatalf("GFM completions = %+v, %v", items, err)
	}
}

func TestClosedDocumentDoesNotPublishAsyncNotifications(t *testing.T) {
	server := NewServer()
	var out strings.Builder
	server.writer = &out
	const uri DocumentURI = "file:///reopened.md"
	old := server.store.Open(TextDocumentItem{URI: uri, Version: 1, Text: "# Old"})
	server.store.Close(uri)
	server.store.Open(TextDocumentItem{URI: uri, Version: 1, Text: "# Replacement"})
	t.Cleanup(func() { server.store.Close(uri) })
	if err := server.asyncPublishDocumentReady(old); err != nil || out.Len() != 0 {
		t.Fatalf("closed snapshot published %q (error: %v)", out.String(), err)
	}
}
