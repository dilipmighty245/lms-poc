package graph

import (
	"encoding/json"
	"testing"
)

func TestVersionContentHash(t *testing.T) {
	original := Version{Number: 1, State: "draft", Outcomes: []string{"Understand", "Apply"}, Modules: []Module{{ID: "m1", Title: "Module", Lessons: []Lesson{{ID: "l1", Title: "Lesson", Kind: "text", Body: "<p>こんにちは</p>", Minutes: 5}, {ID: "l2", Title: "Second", Kind: "link", Body: "https://example.test", Minutes: 1}}}, {ID: "m2", Title: "Other", Lessons: []Lesson{}}}}
	clone := func() Version {
		b, _ := json.Marshal(original)
		var v Version
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	want := versionContentHash(&original)
	for name, edit := range map[string]func(*Version){
		"outcome":        func(v *Version) { v.Outcomes[0] = "Changed" },
		"outcome order":  func(v *Version) { v.Outcomes[0], v.Outcomes[1] = v.Outcomes[1], v.Outcomes[0] },
		"module id":      func(v *Version) { v.Modules[0].ID = "new" },
		"module title":   func(v *Version) { v.Modules[0].Title = "new" },
		"module order":   func(v *Version) { v.Modules[0], v.Modules[1] = v.Modules[1], v.Modules[0] },
		"lesson id":      func(v *Version) { v.Modules[0].Lessons[0].ID = "new" },
		"lesson title":   func(v *Version) { v.Modules[0].Lessons[0].Title = "new" },
		"lesson kind":    func(v *Version) { v.Modules[0].Lessons[0].Kind = "link" },
		"lesson minutes": func(v *Version) { v.Modules[0].Lessons[0].Minutes++ },
		"lesson body":    func(v *Version) { v.Modules[0].Lessons[0].Body = "new" },
		"lesson order":   func(v *Version) { ls := v.Modules[0].Lessons; ls[0], ls[1] = ls[1], ls[0] },
	} {
		t.Run(name, func(t *testing.T) {
			v := clone()
			edit(&v)
			if versionContentHash(&v) == want {
				t.Fatal("content edit did not change hash")
			}
		})
	}
	v := clone()
	v.Number = 99
	v.State = "retired"
	v.PublishedAt = 123
	v.ContentHash = "ignored"
	if versionContentHash(&v) != want {
		t.Fatal("publication metadata changed content hash")
	}
	if versionContentHash(&Version{}) != versionContentHash(&Version{Outcomes: []string{}, Modules: []Module{}}) {
		t.Fatal("nil and empty arrays differ")
	}
}
