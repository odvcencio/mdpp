package mdpp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDirectiveGrammarSharesAttributesWithEdits(t *testing.T) {
	input := "`not a directive`\n\n" +
		`:::motion "Intro {draft} and \"notes\"" {#opening .wide cue = arrival after='intro' label="Room } A"}` +
		"\nBody\n:::\n"
	doc := MustParse([]byte(input))
	dirs := doc.Root.Find(NodeContainerDirective)
	if len(dirs) != 1 || !doc.StructureCertified() {
		t.Fatalf("directive: %v\n%s", doc.Diagnostics(), fullNodeDump(doc.Root))
	}
	node := dirs[0]
	var attrs map[string]string
	if err := json.Unmarshal([]byte(node.Attr("attrs")), &attrs); err != nil {
		t.Fatal(err)
	}
	if node.Attr("id") != "opening" || node.Attr("class") != "wide" ||
		node.Attr("title") != `Intro {draft} and "notes"` || attrs["label"] != "Room } A" || attrs["cue"] != "arrival" {
		t.Fatalf("directive %v with attributes %v", node.Attrs, attrs)
	}

	edit, err := EditDirectiveAttributes(doc, node.Range.StartByte, map[string]string{"cue": "next", "mode": "rehearsal"})
	if err != nil {
		t.Fatal(err)
	}
	want := `:::motion "Intro {draft} and \"notes\"" {#opening .wide cue = next after='intro' label="Room } A" mode="rehearsal"}`
	if edit.NewText != want || !strings.HasPrefix(input[edit.Range.EndByte:], "\nBody\n") {
		t.Fatalf("directive edit = %+v, want %q", edit, want)
	}
}

func TestMalformedDirectiveAttributesWithholdEdits(t *testing.T) {
	source := []byte(":::note {title=\"unclosed}\nbody\n:::\n")
	doc := MustParse(source)
	if doc.StructureCertified() || len(doc.Root.Find(NodeContainerDirective)) != 1 ||
		len(doc.Diagnostics()) != 1 || doc.Diagnostics()[0].Code != DiagDirectiveAttributes {
		t.Fatalf("directive diagnostics: %v", doc.Diagnostics())
	}
	if _, err := EditDirectiveAttributes(doc, 0, map[string]string{"title": "fixed"}); err == nil {
		t.Fatal("malformed group offered an attribute edit")
	}
}

func TestDirectiveEditCanClearAnUnquotedValue(t *testing.T) {
	input := ":::note {label=before}\nBody\n:::\n"
	doc := MustParse([]byte(input))
	edit, err := EditDirectiveAttributes(doc, 0, map[string]string{"label": ""})
	if err != nil {
		t.Fatal(err)
	}
	edited := MustParse([]byte(edit.NewText + input[edit.Range.EndByte:]))
	node := edited.Root.Find(NodeContainerDirective)[0]
	var attrs map[string]string
	if err := json.Unmarshal([]byte(node.Attr("attrs")), &attrs); err != nil || !edited.StructureCertified() {
		t.Fatalf("clearing the attribute made %q invalid: %v, %+v", edit.NewText, err, edited.Diagnostics())
	}
	if value, ok := attrs["label"]; !ok || value != "" {
		t.Fatalf("label = %q, present %v", value, ok)
	}
}

func TestDirectiveGrammarRequiresAttributeSeparators(t *testing.T) {
	for _, group := range []string{"{title=\"one\"state=ready}", "{title='one'#id}"} {
		doc := MustParse([]byte(":::note " + group + "\nbody\n:::\n"))
		if doc.StructureCertified() || len(doc.Diagnostics()) != 1 || doc.Diagnostics()[0].Code != DiagDirectiveAttributes {
			t.Errorf("group %q: expected attribute diagnostic, got %v", group, doc.Diagnostics())
		}
	}
	attrs, ok := readDirectiveAttributes("{\t#id .wide title = \"one\"\tstate=ready  }")
	if !ok || len(attrs) != 4 || attrs[2].value != "one" || attrs[3].value != "ready" {
		t.Fatalf("spaced attributes = %+v, %v", attrs, ok)
	}
}
