package service

import (
	"context"
	"fmt"
	"testing"
)

// 0.106.0: a list page may hold up to 1000 files (the site's Files list asks
// for whole spaces); history pages stay at 100.
func TestListPageLimit(t *testing.T) {
	ctx := context.Background()
	_, _, do := folderFilesHarness(t)
	text := "x"
	for i := 0; i < 120; i++ {
		do(ctx, "write", Input{Path: fmt.Sprintf("notes/n%03d.md", i), Text: &text}, "")
	}
	all := do(ctx, "list", Input{Limit: maxListLimit}, "").(ListResult)
	if len(all.Files) < 120 || all.NextCursor != nil {
		t.Fatalf("one page of %d: %d files, cursor %v", maxListLimit, len(all.Files), all.NextCursor)
	}
	paged := do(ctx, "list", Input{Limit: 100}, "").(ListResult)
	if len(paged.Files) != 100 || paged.NextCursor == nil {
		t.Fatalf("a page of 100: %d files, cursor %v", len(paged.Files), paged.NextCursor)
	}
	do(ctx, "list", Input{Limit: maxListLimit + 1}, "invalid_request")
	do(ctx, "history", Input{ID: all.Files[0].ID, Limit: 101}, "invalid_request")

	for query, ok := range map[string]bool{
		"limit=1000": true, "limit=1001": false, "limit=100": true, "limit=0": false,
	} {
		in, err := parseQuery(query, "list")
		if (err == nil) != ok || (ok && in.Limit < 1) {
			t.Errorf("list %s: %+v, %v", query, in.Limit, err)
		}
	}
	if _, err := parseQuery("limit=101", "history"); err == nil {
		t.Error("history took limit=101")
	}
}
