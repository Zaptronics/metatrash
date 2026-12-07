package service

import (
	"encoding/json"
	"testing"
)

// The change sets live editing exchanges with CodeMirror (0.123.0): applied
// in UTF-16 units, made from two texts, and merged three ways.
func TestLiveChanges(t *testing.T) {
	apply := func(text, changes string) (string, error) {
		out, err := applyChanges(newLiveDoc(text), json.RawMessage(changes))
		return out.String(), err
	}
	cases := []struct{ text, changes, want string }{
		{"hello", `[5,[0,"!"]]`, "hello!"},
		{"hello", `[[5,"bye"]]`, "bye"},
		{"a\nb", `[2,[1,"x","y"]]`, "a\nx\ny"},
		// An emoji is two UTF-16 units, as the editor counts it.
		{"😀x", `[2,[1]]`, "😀"},
		{"ab", `[1,[0],1]`, "ab"},
	}
	for _, c := range cases {
		got, err := apply(c.text, c.changes)
		if err != nil || got != c.want {
			t.Errorf("%q %s: %q %v", c.text, c.changes, got, err)
		}
	}
	for _, bad := range []string{`[4]`, `[6]`, `[[6]]`, `[1,["x"]]`, `{}`, `[-1,6]`, `[5,[0,7]]`} {
		if _, err := apply("hello", bad); err == nil {
			t.Errorf("%s applied", bad)
		}
	}

	// changesJSON turns one text into the other, touching only what changed.
	pairs := [][2]string{
		{"", "new\n"},
		{"one\ntwo\nthree\n", "one\n2\nthree\n"},
		{"one\ntwo\nthree\n", "zero\none\ntwo\nthree\nfour\n"},
		{"one\ntwo\nthree", ""},
		{"😀 smile\nend\n", "😀 smiles\nend\n"},
		{"a\nb\nc\nd\n", "a\nB\nc\nD\n"},
	}
	for _, p := range pairs {
		changes := changesJSON(p[0], p[1])
		got, err := apply(p[0], string(changes))
		if err != nil || got != p[1] {
			t.Errorf("%q -> %q: %s gives %q %v", p[0], p[1], changes, got, err)
		}
	}
	if got := string(changesJSON("a\nb\nc\nd\n", "a\nB\nc\nD\n")); got != `[2,[1,"B"],3,[1,"D"],1]` {
		t.Errorf("two separate changes: %s", got)
	}

	// merge3 takes both sides' separate changes, and refuses a clash.
	base := "one\ntwo\nthree\nfour\n"
	if got, ok := merge3(base, "ONE\ntwo\nthree\nfour\n", "one\ntwo\nthree\nFOUR\n"); !ok || got != "ONE\ntwo\nthree\nFOUR\n" {
		t.Errorf("separate: %q %v", got, ok)
	}
	if got, ok := merge3(base, "one\nTWO\nthree\nfour\n", "one\nTWO\nthree\nfour\n"); !ok || got != "one\nTWO\nthree\nfour\n" {
		t.Errorf("same change: %q %v", got, ok)
	}
	if _, ok := merge3(base, "one\n2\nthree\nfour\n", "one\nzwei\nthree\nfour\n"); ok {
		t.Error("clash merged")
	}
	if got, ok := merge3(base, base+"five\n", "zero\n"+base); !ok || got != "zero\n"+base+"five\n" {
		t.Errorf("both ends: %q %v", got, ok)
	}
}
