package service

import (
	"encoding/json"
	"testing"

	metatrash "metatrash.com/metatrash"
	"metatrash.com/metatrash/extension"
)

// Claude's connector directory refuses a server whose tools lack a title or
// a readOnlyHint/destructiveHint annotation (Core 0.156.0).
func TestEveryToolHasTitleAndHint(t *testing.T) {
	var catalog struct {
		Tools        []map[string]any `json:"tools"`
		AccountTools []map[string]any `json:"accountTools"`
	}
	if err := json.Unmarshal(metatrash.ToolSchema, &catalog); err != nil {
		t.Fatal(err)
	}
	all := append(catalog.Tools, catalog.AccountTools...)
	if len(all) < 20 {
		t.Fatalf("only %d tools", len(all))
	}
	for _, tool := range all {
		if title, _ := tool["title"].(string); title == "" {
			t.Errorf("%v has no title", tool["name"])
		}
		annotations, _ := tool["annotations"].(map[string]any)
		if title, _ := annotations["title"].(string); title == "" || title != tool["title"] {
			t.Errorf("%v: annotations.title %q, want the tool's title", tool["name"], title)
		}
		_, ro := annotations["readOnlyHint"]
		_, de := annotations["destructiveHint"]
		if !ro && !de {
			t.Errorf("%v has neither readOnlyHint nor destructiveHint", tool["name"])
		}
	}
}

func TestModuleToolTitleAndHints(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{}}`)
	cases := []struct {
		tool            extension.Tool
		title           string
		readOnly, destr bool
		wantAnnotations bool
	}{
		{extension.Tool{Name: "plain", Description: "d", InputSchema: schema}, "", false, false, false},
		{extension.Tool{Name: "peek", Title: "Peek", ReadOnly: true, Description: "d", InputSchema: schema}, "Peek", true, false, true},
		{extension.Tool{Name: "zap", Title: "Zap", Destructive: true, Description: "d", InputSchema: schema}, "Zap", false, true, true},
	}
	for _, c := range cases {
		m, err := prepareModuleTool(c.tool)
		if err != nil {
			t.Fatal(err)
		}
		if m.mcpTool.Title != c.title {
			t.Errorf("%s: title %q", c.tool.Name, m.mcpTool.Title)
		}
		if (m.mcpTool.Annotations != nil) != c.wantAnnotations {
			t.Fatalf("%s: annotations %v", c.tool.Name, m.mcpTool.Annotations)
		}
		if a := m.mcpTool.Annotations; a != nil {
			if a.Title != c.title {
				t.Errorf("%s: annotations.title %q", c.tool.Name, a.Title)
			}
			if a.ReadOnlyHint != c.readOnly {
				t.Errorf("%s: readOnlyHint %v", c.tool.Name, a.ReadOnlyHint)
			}
			if !c.readOnly && (a.DestructiveHint == nil || *a.DestructiveHint != c.destr) {
				t.Errorf("%s: destructiveHint %v", c.tool.Name, a.DestructiveHint)
			}
		}
	}
}
