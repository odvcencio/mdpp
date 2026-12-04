package mdpp

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	gotreesitter "github.com/odvcencio/gotreesitter"
)

func TestGFMParserUsesCurrentDefinitionsAcrossEdits(t *testing.T) {
	opts := ParseOptions{Profile: ProfileGFM}
	parser := NewParserWithOptions(opts)
	defer parser.Close()
	source := []byte("# Title\n\n[read][ref] or www.example.org.\n\n[ref]: /first\n")
	doc, err := parser.Parse(source)
	if err != nil {
		t.Fatal(err)
	}
	if doc.ParseOptions() != opts || parser.prevTree == nil {
		t.Fatal("parser did not apply options and retain a concrete tree")
	}
	start := bytes.Index(source, []byte("/first"))
	line, col := sourceLineCol(source, start)
	next := bytes.Replace(source, []byte("/first"), []byte("/updated"), 1)
	edited, err := parser.ParseIncremental(next, gotreesitter.InputEdit{
		StartByte:   uint32(start),
		OldEndByte:  uint32(start + len("/first")),
		NewEndByte:  uint32(start + len("/updated")),
		StartPoint:  gotreesitter.Point{Row: uint32(line - 1), Column: uint32(col - 1)},
		OldEndPoint: gotreesitter.Point{Row: uint32(line - 1), Column: uint32(col - 1 + len("/first"))},
		NewEndPoint: gotreesitter.Point{Row: uint32(line - 1), Column: uint32(col - 1 + len("/updated"))},
	})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := ParseWithOptions(next, opts)
	if err != nil {
		t.Fatal(err)
	}
	gotHTML, err := Render(edited, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantHTML, err := Render(fresh, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotHTML, wantHTML) || !bytes.Contains(gotHTML, []byte(`href="/updated"`)) ||
		!bytes.Contains(gotHTML, []byte(`href="http://www.example.org"`)) ||
		!reflect.DeepEqual(edited.Outline(next), fresh.Outline(next)) {
		t.Fatalf("incremental HTML or outline diverged:\n%s\nfresh:\n%s", gotHTML, wantHTML)
	}
}

func TestGFMParserBudgetFallbackRetainsDialect(t *testing.T) {
	opts := ParseOptions{Profile: ProfileGFM, WorkBudget: 1, DisableBareAutolinks: true}
	parser := NewParserWithOptions(opts)
	defer parser.Close()
	d, err := parser.Parse([]byte("www.example.org\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if d.ParseOptions() != opts || d.StructureCertified() || !d.SourceHadCarriageReturns() || parser.prevTree != nil ||
		!strings.Contains(string(d.Source), "www.example.org") {
		t.Fatalf("unexpected budget fallback: %+v %v", d.ParseOptions(), d.Diagnostics())
	}
}
