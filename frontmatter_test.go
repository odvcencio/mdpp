package mdpp

import (
	"errors"
	"strings"
	"testing"
)

func TestReadFrontmatterPreservesRawScalarAndBody(t *testing.T) {
	for _, tc := range []struct{ marker, value, want string }{
		{"|", "first\r\n  ---\r\n  second", "first\n---\nsecond\n"},
		{"|-", "first", "first"},
		{"|+", "first\r\n", "first\n\n"},
		{">", "first\r\n  second", "first second\n"},
	} {
		t.Run(tc.marker, func(t *testing.T) {
			raw := []byte("\xef\xbb\xbf---\r\nsummary: " + tc.marker + "\r\n  " + tc.value + "\r\n---\r\n# Body")
			block, err := ReadFrontmatter(raw, 0)
			if err != nil || block == nil {
				t.Fatalf("ReadFrontmatter = %+v, %v", block, err)
			}
			if block.Values["summary"] != tc.want ||
				string(raw[block.Opening.Start:block.Opening.End]) != "---\r\n" ||
				string(raw[block.YAML.Start:block.YAML.End]) != "summary: "+tc.marker+"\r\n  "+tc.value+"\r\n" ||
				string(raw[block.Closing.Start:block.Closing.End]) != "---\r\n" ||
				string(raw[block.Body.Start:block.Body.End]) != "# Body" {
				t.Fatalf("block = %+v", block)
			}
			doc := MustParse(raw)
			if doc.Frontmatter()["summary"] != tc.want || len(doc.Root.Find(NodeHeading)) != 1 {
				t.Fatalf("parsed values = %v:\n%s", doc.Frontmatter(), fullNodeDump(doc.Root))
			}
		})
	}
}

func TestReadFrontmatterDistinguishesAbsentMalformedAndLimit(t *testing.T) {
	for _, noBlock := range []string{"# title", "---\nplain body", "--- text\n---", "----\n---"} {
		if block, err := ReadFrontmatter([]byte(noBlock), 0); block != nil || err != nil {
			t.Errorf("%q = %+v, %v", noBlock, block, err)
		}
	}
	for _, scalar := range []string{"null", "true", "[one, two]"} {
		input := []byte("---\n" + scalar + "\n---\n")
		if block, err := ReadFrontmatter(input, 0); block == nil || !errors.Is(err, ErrMalformedFrontmatter) {
			t.Errorf("non-mapping metadata %q = %+v, %v", scalar, block, err)
		}
	}
	raw := []byte("---\nx: [a\n---\n# Body")
	if block, err := ReadFrontmatter(raw, 0); block == nil || !errors.Is(err, ErrMalformedFrontmatter) {
		t.Fatalf("malformed metadata = %+v, %v", block, err)
	}
	doc := MustParse(raw)
	headings := doc.Headings()
	if len(doc.Diagnostics()) != 1 || doc.Diagnostics()[0].Code != DiagFrontmatter ||
		doc.Frontmatter() != nil || len(doc.Root.Find(NodeFrontmatter)) != 0 ||
		len(headings) == 0 || headings[len(headings)-1].Text != "Body" {
		t.Fatalf("malformed metadata: diagnostics = %v\n%s", doc.Diagnostics(), fullNodeDump(doc.Root))
	}
	if block, err := ReadFrontmatter(raw, 9); block != nil || !errors.Is(err, ErrFrontmatterLimit) {
		t.Fatalf("limited metadata = %+v, %v", block, err)
	}
	valid := []byte("---\rx: y\r---")
	if block, err := ReadFrontmatter(valid, len(valid)); err != nil || block == nil || block.Values["x"] != "y" {
		t.Fatalf("EOF delimiter = %+v, %v", block, err)
	}
	valid = []byte("---\nx: y\n---\n" + strings.Repeat("body", 100))
	if block, err := ReadFrontmatter(valid, len("---\nx: y\n---\n")); err != nil || block == nil || block.Values["x"] != "y" {
		t.Fatalf("limit applies to frontmatter only: %+v, %v", block, err)
	}
	doc, _ = ParseWithOptions(valid, ParseOptions{Profile: ProfileGFM})
	if doc.Frontmatter() != nil || len(doc.Root.Find(NodeFrontmatter)) != 0 {
		t.Fatal("GFM parsed YAML frontmatter")
	}
}
