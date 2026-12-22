package service

import (
	"context"
	"embed"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Guides to the file formats Metatrash draws as more than text (0.145.0):
// drawings, boards, lenses (Obsidian bases) and the views over them
// (calendar, tasks, timeline). An agent asks with the file_formats tool before writing one,
// so it writes what the app shows, not a guess.
//
//go:embed formats/*.md
var formatGuides embed.FS

// formatKinds names the guides: kind -> file in formats/.
func formatKinds() []string {
	entries, _ := formatGuides.ReadDir("formats")
	kinds := make([]string, 0, len(entries))
	for _, e := range entries {
		kinds = append(kinds, strings.TrimSuffix(e.Name(), ".md"))
	}
	sort.Strings(kinds)
	return kinds
}

// formatGuide is one guide's text, or every guide when kind is "" or "all".
func formatGuide(kind string) (string, error) {
	if kind == "" || kind == "all" {
		var b strings.Builder
		for i, k := range formatKinds() {
			text, _ := formatGuides.ReadFile("formats/" + k + ".md")
			if i > 0 {
				b.WriteString("\n\n")
			}
			b.Write(text)
		}
		return b.String(), nil
	}
	if kind == "base" {
		// Obsidian's name for a lens (0.152.1 renamed the guide): agents that
		// learnt "base" still get it.
		kind = "lens"
	}
	for _, k := range formatKinds() {
		if k == kind {
			text, _ := formatGuides.ReadFile("formats/" + k + ".md")
			return string(text), nil
		}
	}
	return "", invalid("kind is one of " + strings.Join(formatKinds(), ", ") + ", or all.")
}

// mcpFileFormats answers the file_formats tool: no space, nothing read
// from storage, so no access check; a rate limit per grant all the same.
func (h *httpAdapter) mcpFileFormats(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	identity, ok := ctx.Value(mcpIdentityKey{}).(mcpIdentity)
	if !ok || identity.oauth == nil {
		return mcpFailure(problem(401, "unauthorized", "Missing transport credentials.")), nil
	}
	var args struct {
		Kind string `json:"kind"`
	}
	raw := req.Params.Arguments
	if len(raw) > 0 && string(raw) != "null" {
		if len(raw) > 256 || strictJSON(raw, &args) != nil {
			return mcpFailure(invalid("file_formats takes only kind.")), nil
		}
	}
	if err := h.service.rates.reserve(allowance{"oauth:formats:" + identity.oauth.GrantID, 60, 60}); err != nil {
		return mcpFailure(err), nil
	}
	text, err := formatGuide(args.Kind)
	if err != nil {
		return mcpFailure(err), nil
	}
	// The guide itself as the text an agent reads (Markdown, not escaped JSON).
	value := map[string]any{"kinds": formatKinds(), "guide": text}
	return &mcp.CallToolResult{StructuredContent: value, Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
}
