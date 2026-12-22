package service

import (
	"encoding/json"
	"strings"
	"testing"

	metatrash "metatrash.com/metatrash"
)

func TestFormatGuides(t *testing.T) {
	kinds := formatKinds()
	for _, want := range []string{"canvas", "drawing", "lens"} {
		found := false
		for _, k := range kinds {
			found = found || k == want
		}
		if !found {
			t.Fatalf("no %s guide in %v", want, kinds)
		}
	}
	for _, k := range kinds {
		text, err := formatGuide(k)
		if err != nil || !strings.HasPrefix(text, "# ") {
			t.Fatalf("%s: %v %q", k, err, text[:min(40, len(text))])
		}
	}
	all, err := formatGuide("")
	if err != nil || !strings.Contains(all, "# Drawings (Excalidraw)") || !strings.Contains(all, "# Boards (JSON Canvas)") {
		t.Fatalf("all: %v", err)
	}
	if lens, _ := formatGuide("lens"); !strings.HasPrefix(lens, "# Lenses") {
		t.Fatalf("lens guide: %q", lens[:min(40, len(lens))])
	}
	if old, err := formatGuide("base"); err != nil || !strings.HasPrefix(old, "# Lenses") {
		t.Fatalf("base (Obsidian's name) should give the lens guide: %v", err)
	}
	if _, err := formatGuide("../secrets"); err == nil || !strings.Contains(err.Error(), "drawing") {
		t.Fatalf("unknown kind: %v", err)
	}
	// The drawing guide's example is a drawing the app reads.
	text, _ := formatGuide("drawing")
	start := strings.Index(text, "Example (two boxes")
	block := text[strings.Index(text[start:], "```json\n")+start+8:]
	block = block[:strings.Index(block, "```")]
	var scene struct {
		Type     string           `json:"type"`
		Elements []map[string]any `json:"elements"`
	}
	if err := json.Unmarshal([]byte(block), &scene); err != nil || scene.Type != "excalidraw" || len(scene.Elements) != 3 {
		t.Fatalf("example: %v %+v", err, scene)
	}
	// The tool is in the schema the MCP server reads.
	var catalog struct {
		AccountTools []struct{ Name string } `json:"accountTools"`
	}
	if err := json.Unmarshal(metatrash.ToolSchema, &catalog); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range catalog.AccountTools {
		found = found || tool.Name == "file_formats"
	}
	if !found {
		t.Fatal("file_formats missing from api/tool-schema.json")
	}
}
