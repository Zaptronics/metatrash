package service

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestParseLinks(t *testing.T) {
	text := "---\ntitle: [x](front.md)\n---\n# Page\n\nSee [a](a.md), ![pic](assets/My%20Pic.png \"title\") and [b](<../b c.md#top>).\n" +
		"Web [w](https://x.com/a.md), mail [m](mailto:a@b), site [s](/docs/), anchor [h](#top), code `[c](code.md)`.\n" +
		"```\n[f](fenced.md)\n```\n[ref]: ./r.md?x=1\n[p](wiki(1).md)\n"
	var got []string
	for _, l := range parseLinks(text) {
		got = append(got, l.path+"|"+text[l.start:l.end])
	}
	want := "a.md|a.md assets/My Pic.png|assets/My%20Pic.png ../b c.md|../b c.md ./r.md|./r.md wiki(1).md|wiki(1).md"
	if strings.Join(got, " ") != want {
		t.Fatalf("links:\n got %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestRewriteLinks(t *testing.T) {
	text := "[a](a.md#s) [p](<pics/x y.png>) [q](pics/x%20y.png) [d](./pics/) [o](other.md)\n"
	links := parseLinks(text)
	// The folder pics moves to assets/pics; the file stays.
	out, n := rewriteLinks(text, links, "notes/n.md", "notes/n.md", pathMoves{from: "notes/pics/", to: "assets/pics/", folder: true})
	if n != 3 || out != "[a](a.md#s) [p](<../assets/pics/x y.png>) [q](../assets/pics/x%20y.png) [d](../assets/pics/) [o](other.md)\n" {
		t.Fatalf("folder move: %d %q", n, out)
	}
	// The file itself moves; its links to what stayed are written from its new place.
	out, n = rewriteLinks(text, links, "notes/n.md", "archive/2026/n.md", pathMoves{from: "notes/n.md", to: "archive/2026/n.md"})
	if n != 5 || !strings.HasPrefix(out, "[a](../../notes/a.md#s) [p](<../../notes/pics/x y.png>)") || !strings.Contains(out, "[d](../../notes/pics/)") {
		t.Fatalf("file move: %d %q", n, out)
	}
}

// Item 17 b and c (0.116.0): GET links lists the files linking to a path, and
// a move with updateLinks rewrites the links it would break, in one commit.
func TestMoveUpdatesMarkdownLinks(t *testing.T) {
	_, owned, do := folderFilesHarness(t)
	agent := context.Background()
	text := func(s string) *string { return &s }
	read := func(p string) string {
		t.Helper()
		b, err := owned.blob(agent, mustFiles(t, owned)[p].Blob)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	do(agent, "write", Input{Path: "guide/setup.md", Text: text("# Setup\nSee [the FAQ](faq.md#top) and [home](../index.md).\n")}, "")
	do(agent, "write", Input{Path: "guide/faq.md", Text: text("# FAQ\nBack to [setup](setup.md).\n")}, "")
	do(agent, "write", Input{Path: "index.md", Text: text("# Home\n- [Setup](guide/setup.md)\n- [Guide](guide/)\n- [Away](https://example.com/guide/setup.md)\n")}, "")

	links := do(agent, "links", Input{Path: "guide/setup.md"}, "").(LinksResult)
	if len(links.LinkedFrom) != 2 || links.LinkedFrom[0].Path != "guide/faq.md" || links.LinkedFrom[1].Path != "index.md" {
		t.Fatalf("linked from: %+v", links.LinkedFrom)
	}
	folder := do(agent, "links", Input{Path: "guide"}, "").(LinksResult)
	if !folder.Folder || len(folder.LinkedFrom) != 1 || folder.LinkedFrom[0].Links != 2 {
		t.Fatalf("folder linked from: %+v", folder)
	}

	// Without updateLinks a move leaves links as they were.
	do(agent, "move", Input{From: "guide/faq.md", To: "guide/help/faq.md"}, "")
	if !strings.Contains(read("guide/setup.md"), "(faq.md#top)") {
		t.Fatal("links changed without updateLinks")
	}
	do(agent, "move", Input{From: "guide/help/faq.md", To: "guide/faq.md"}, "")

	// A file move: links to it and its own links follow.
	m := do(agent, "move", Input{From: "guide/setup.md", To: "start/setup.md", UpdateLinks: true}, "").(Mutation)
	if m.Links == nil || strings.Join(m.Links.Updated, " ") != "guide/faq.md index.md start/setup.md" {
		t.Fatalf("updated: %+v", m.Links)
	}
	if got := read("start/setup.md"); got != "# Setup\nSee [the FAQ](../guide/faq.md#top) and [home](../index.md).\n" {
		t.Fatalf("moved file: %q", got)
	}
	// The answer describes the moved file as it is now, not before (0.119.2).
	if now := mustFiles(t, owned)["start/setup.md"]; m.File.Blob != now.Blob || m.File.Bytes != now.Bytes || m.File.Bytes != int64(len(read("start/setup.md"))) {
		t.Fatalf("answered file %s %d, stored %s %d", m.File.Blob, m.File.Bytes, now.Blob, now.Bytes)
	}
	if got := read("guide/faq.md"); got != "# FAQ\nBack to [setup](../start/setup.md).\n" {
		t.Fatalf("faq: %q", got)
	}
	if got := read("index.md"); !strings.Contains(got, "[Setup](start/setup.md)") || !strings.Contains(got, "(https://example.com/guide/setup.md)") {
		t.Fatalf("index: %q", got)
	}
	hist := do(agent, "history", Input{ID: mustFiles(t, owned)["index.md"].ID}, "").(HistoryResult)
	if hist.Entries[0].Revision != m.NewState {
		t.Fatal("links changed in another commit")
	}

	// A folder move: links from outside follow, links inside it stay.
	m = do(agent, "move", Input{From: "guide", To: "docs/guide", UpdateLinks: true}, "").(Mutation)
	if got := read("index.md"); !strings.Contains(got, "[Guide](docs/guide/)") {
		t.Fatalf("index after folder move: %q", got)
	}
	if got := read("docs/guide/faq.md"); got != "# FAQ\nBack to [setup](../../start/setup.md).\n" {
		t.Fatalf("faq after folder move: %q", got)
	}
	if got := read("start/setup.md"); !strings.Contains(got, "(../docs/guide/faq.md#top)") {
		t.Fatalf("setup after folder move: %q", got)
	}
}

// Listing a space (opening it) reads its links in the background, so the
// first links lookup doesn't read every Markdown file itself (0.119.2).
func TestListWarmsLinks(t *testing.T) {
	_, owned, do := folderFilesHarness(t)
	agent := context.Background()
	text := func(s string) *string { return &s }
	do(agent, "write", Input{Path: "notes/warm.md", Text: text("# Warm\nSee [a](a.md) and [b](b.md).\n")}, "")
	blob := mustFiles(t, owned)["notes/warm.md"].Blob
	linkCache.Lock()
	delete(linkCache.byBlob, blob)
	linkCache.Unlock()
	do(agent, "list", Input{}, "")
	deadline := time.Now().Add(5 * time.Second)
	for {
		linkCache.Lock()
		links, ok := linkCache.byBlob[blob]
		linkCache.Unlock()
		if ok {
			if len(links) != 2 {
				t.Fatalf("links read: %+v", links)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("listing the space did not read its links")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
