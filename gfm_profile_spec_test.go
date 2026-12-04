package mdpp

import (
	"encoding/json"
	"sort"
	"testing"
)

// Both unmodified fixture sets must pass. GFM 0.29 and modern CommonMark
// use different HTML for redundant nested strong tags, so select the
// historical rendering only when checking the older spec.
func gfmProfileSpecResults(t testing.TB, file string) (passBySection map[string][2]int, failing []int) {
	data, err := specFiles.ReadFile("testdata/spec/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var examples []markdownSpecExample
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	passBySection = map[string][2]int{}
	for _, example := range examples {
		if example.Ext == "disabled" {
			continue
		}
		counts := passBySection[example.Section]
		counts[1]++
		doc, err := ParseWithOptions([]byte(example.Markdown), ParseOptions{Profile: ProfileGFM, DisableBareAutolinks: example.Ext != "autolink"})
		ok := err == nil
		if ok {
			options := RenderOptions{
				UnsafeHTML: true, ImageTitleAttribute: true,
				DisableGFMTagFilter: example.Ext != "tagfilter",
				FlattenNestedStrong: file == "gfm-0.29.json",
			}
			var got []byte
			got, err = Render(doc, options)
			ok = err == nil && normalizeSpecHTML(string(got)) == normalizeSpecHTML(example.HTML)
		}
		if ok {
			counts[0]++
		} else {
			failing = append(failing, example.Example)
		}
		passBySection[example.Section] = counts
	}
	sort.Ints(failing)
	return passBySection, failing
}

func TestGFMProfileSpecExamples(t *testing.T) {
	for _, file := range []string{"commonmark-0.31.2.json", "gfm-0.29.json"} {
		sections, failing := gfmProfileSpecResults(t, file)
		var names []string
		pass, total := 0, 0
		for name, c := range sections {
			names = append(names, name)
			pass += c[0]
			total += c[1]
		}
		sort.Strings(names)
		for _, name := range names {
			t.Logf("GFMPROFILE %s / %s: pass %d/%d", file, name, sections[name][0], sections[name][1])
		}
		t.Logf("GFMPROFILE %s: pass %d/%d, failing %v", file, pass, total, failing)
		if len(failing) != 0 {
			t.Errorf("%s: failing examples in the GFM profile: %v", file, failing)
		}
	}
}
