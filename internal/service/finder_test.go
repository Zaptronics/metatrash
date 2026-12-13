package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type wikiFixture struct {
	Files   []string            `json:"files"`
	Aliases map[string][]string `json:"aliases"`
	Resolve []struct {
		Name, From, Want string
	} `json:"resolve"`
	Parse []struct {
		Inner, Name string
	} `json:"parse"`
	Tags []struct {
		Text string   `json:"text"`
		Tags []string `json:"tags"`
	} `json:"tags"`
}

// The shared wiki-link fixture (testdata/wikilinks.json): Go must find and
// read wiki links exactly as the Viewer (TypeScript) and the desktop (Rust).
func TestWikiLinkFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/wikilinks.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx wikiFixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	aliases := map[string][]string{}
	for note, list := range fx.Aliases {
		for _, a := range list {
			aliases[strings.ToLower(a)] = append(aliases[strings.ToLower(a)], filepath.ToSlash(findFile(fx.Files, note)))
		}
	}
	w := newWikiResolver(fx.Files, aliases)
	for _, c := range fx.Resolve {
		if got := w.resolve(c.Name, fileFolder(c.From)); got != c.Want {
			t.Errorf("resolve %q from %q: got %q want %q", c.Name, c.From, got, c.Want)
		}
	}
	for _, c := range fx.Parse {
		got := parseNote("[[" + c.Inner + "]]")
		name := ""
		if len(got.Wiki) == 1 {
			name = got.Wiki[0].Name
		}
		if name != c.Name {
			t.Errorf("parse [[%s]]: got %q want %q", c.Inner, name, c.Name)
		}
	}
	for _, c := range fx.Tags {
		got := parseNote(c.Text).Tags
		if got == nil {
			got = []string{}
		}
		if !reflect.DeepEqual(got, c.Tags) {
			t.Errorf("tags of %q: got %q want %q", c.Text, got, c.Tags)
		}
	}
}

func findFile(files []string, note string) string {
	for _, f := range files {
		if strings.TrimSuffix(filepath.Base(f), ".md") == note {
			return f
		}
	}
	return ""
}

func TestParseNoteFacts(t *testing.T) {
	text := "---\ntags: [project, \"#area/home\"]\naliases:\n  - Big Plan\n  - BP\n---\n# Plan #notatag\n\n" +
		"See [[Ideas]], ![[pics/photo.png|300]] and [[Ideas#Next|next]]. #todo and #todo again, `[[code]]` #1.\n" +
		"```\n[[fenced]] #fenced\n```\n[md](other.md)\n"
	f := parseNote(text)
	if strings.Join(f.Tags, " ") != "project area/home notatag todo" {
		t.Fatalf("tags %q", f.Tags)
	}
	if strings.Join(f.Aliases, "|") != "Big Plan|BP" {
		t.Fatalf("aliases %q", f.Aliases)
	}
	var names []string
	for _, l := range f.Wiki {
		names = append(names, l.Name+"="+text[l.Start:l.End])
		if l.Name == "pics/photo.png" && !l.Embed {
			t.Fatal("embed not marked")
		}
	}
	if strings.Join(names, " ") != "Ideas=Ideas pics/photo.png=pics/photo.png Ideas=Ideas" {
		t.Fatalf("wiki %q", names)
	}
	if len(f.Links) != 1 || f.Links[0].path != "other.md" {
		t.Fatalf("links %+v", f.Links)
	}
	if got := frontMatterValues("tags: one, two three\n", "tags", "tag"); strings.Join(got, " ") != "one two three" {
		t.Fatalf("inline tags %q", got)
	}
}

// Small bug 41 (0.129.0): renaming or moving a note rewrites the wiki links
// that would no longer find it, keeping headings and aliases; links that
// still find it are left alone.
func TestMoveUpdatesWikiLinks(t *testing.T) {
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
	do(agent, "write", Input{Path: "notes/Plan.md", Text: text("# Plan\nSee [[Ideas]].\n")}, "")
	do(agent, "write", Input{Path: "notes/Ideas.md", Text: text("# Ideas\n")}, "")
	do(agent, "write", Input{Path: "index.md", Text: text("# Home\n- [[Plan]] and [[Plan#Next|the next step]]\n- ![[notes/Plan]]\n- [[Plan.md]]\n- `[[Plan]]`\n")}, "")
	do(agent, "write", Input{Path: "other/Plan.md", Text: text("# Another plan\n")}, "")

	// A rename: every link that found notes/Plan.md now names Roadmap.
	m := do(agent, "move", Input{From: "notes/Plan.md", To: "notes/Roadmap.md", UpdateLinks: true}, "").(Mutation)
	if m.Links == nil || strings.Join(m.Links.Updated, " ") != "index.md" {
		t.Fatalf("updated: %+v", m.Links)
	}
	if got := read("index.md"); got != "# Home\n- [[Roadmap]] and [[Roadmap#Next|the next step]]\n- ![[notes/Roadmap]]\n- [[Roadmap.md]]\n- `[[Plan]]`\n" {
		t.Fatalf("index: %q", got)
	}
	// The moved file's own link still finds Ideas from its folder: unchanged.
	if got := read("notes/Roadmap.md"); got != "# Plan\nSee [[Ideas]].\n" {
		t.Fatalf("moved: %q", got)
	}
	// A move to another folder: a bare name that still finds it stays; one
	// that would find another note gets a path.
	do(agent, "write", Input{Path: "zz/Roadmap.md", Text: text("# Other roadmap\n")}, "")
	do(agent, "move", Input{From: "notes/Roadmap.md", To: "deep/a/b/Roadmap.md", UpdateLinks: true}, "")
	if got := read("index.md"); !strings.Contains(got, "[[deep/a/b/Roadmap]]") || !strings.Contains(got, "![[deep/a/b/Roadmap]]") {
		t.Fatalf("index after move: %q", got)
	}
	// Its own link to Ideas still finds the only Ideas: unchanged.
	if got := read("deep/a/b/Roadmap.md"); got != "# Plan\nSee [[Ideas]].\n" {
		t.Fatalf("moved again: %q", got)
	}
	// A folder move.
	do(agent, "move", Input{From: "notes", To: "kept", UpdateLinks: true}, "")
	if got := read("deep/a/b/Roadmap.md"); got != "# Plan\nSee [[Ideas]].\n" {
		t.Fatalf("after folder move: %q", got)
	}
	links := do(agent, "links", Input{Path: "kept/Ideas.md"}, "").(LinksResult)
	if len(links.LinkedFrom) != 1 || links.LinkedFrom[0].Path != "deep/a/b/Roadmap.md" {
		t.Fatalf("ideas linked from: %+v", links.LinkedFrom)
	}
}

func TestLinksBacklinksOutgoingUnlinked(t *testing.T) {
	_, owned, do := folderFilesHarness(t)
	agent := context.Background()
	text := func(s string) *string { return &s }
	do(agent, "write", Input{Path: "people/Ann Smith.md", Text: text("---\naliases: [Ann]\n---\n# Ann\nWorks on [[Budget]] and [[Missing note]]; see [plan](../Plan.md) and ![[Budget]].\n")}, "")
	do(agent, "write", Input{Path: "Budget.md", Text: text("# Budget\nAsk [[Ann Smith]] first.\nThen [[Ann|her]] again.\n")}, "")
	do(agent, "write", Input{Path: "Plan.md", Text: text("# Plan\nAnn will help. Ann Smithers won't. #ann is a tag.\n")}, "")
	do(agent, "write", Input{Path: "Log.md", Text: text("# Log\n[Ann Smith](people/Ann%20Smith.md) called.\n")}, "")
	_ = owned

	l := do(agent, "links", Input{Path: "people/Ann Smith.md", Unlinked: true}, "").(LinksResult)
	if len(l.LinkedFrom) != 2 || l.LinkedFrom[0].Path != "Budget.md" || l.LinkedFrom[0].Links != 2 || len(l.LinkedFrom[0].Lines) != 2 || l.LinkedFrom[0].Lines[0].Line != 2 || l.LinkedFrom[1].Path != "Log.md" {
		t.Fatalf("linked from: %+v", l.LinkedFrom)
	}
	var out []string
	for _, o := range l.Outgoing {
		out = append(out, o.Path+o.Name+map[bool]string{true: "?"}[o.Missing]+map[bool]string{true: "!"}[o.Embed])
	}
	if strings.Join(out, " ") != "Plan.md Budget.md! Missing note?" {
		t.Fatalf("outgoing: %q", out)
	}
	if len(l.Unlinked) != 1 || l.Unlinked[0].Path != "Plan.md" || l.Unlinked[0].Lines[0].Line != 2 {
		t.Fatalf("unlinked: %+v", l.Unlinked)
	}
	if !mentions("ann will help", "ann") || mentions("[[ann]] here", "ann") || mentions("annie", "ann") || mentions("#ann", "ann") || mentions("[ann](x.md)", "ann") {
		t.Fatal("mentions")
	}
}

func TestFindAndTags(t *testing.T) {
	_, _, do := folderFilesHarness(t)
	agent := context.Background()
	text := func(s string) *string { return &s }
	do(agent, "write", Input{Path: "projects/Garden plan.md", Text: text("---\ntags: [home]\n---\n# Garden\nPlant tomatoes in spring. #home/garden\n")}, "")
	do(agent, "write", Input{Path: "Shopping.md", Text: text("---\naliases: [Groceries]\n---\nBuy tomatoes. #home\n")}, "")
	do(agent, "write", Input{Path: "garden/notes.md", Text: text("# Notes\nSee [tools](#garden-tools) and [the list][r].\n\n[r]: #shopping-list\n")}, "")
	do(agent, "write", Input{Path: ".hidden/garden.md", Text: text("# Hidden garden\n")}, "")

	f := do(agent, "find", Input{Query: "garden", Limit: 20}, "").(FindResult)
	var names []string
	for _, n := range f.Names {
		names = append(names, n.Path)
	}
	if len(names) < 2 || names[0] != "projects/Garden plan.md" || strings.Contains(strings.Join(names, " "), ".hidden") {
		t.Fatalf("names: %q", names)
	}
	f = do(agent, "find", Input{Query: "groc", Limit: 20}, "").(FindResult)
	if len(f.Names) != 1 || f.Names[0].Kind != "alias" || f.Names[0].Alias != "Groceries" || f.Names[0].Path != "Shopping.md" {
		t.Fatalf("alias: %+v", f.Names)
	}
	f = do(agent, "find", Input{Query: "tomatoes", Limit: 20}, "").(FindResult)
	if len(f.Text) != 2 || f.Text[0].Kind != "text" || f.Text[0].Line == 0 {
		t.Fatalf("text: %+v / %+v", f.Names, f.Text)
	}
	f = do(agent, "find", Input{Query: "garden", Limit: 20, Hidden: true}, "").(FindResult)
	if !strings.Contains(func() string {
		var s []string
		for _, n := range f.Names {
			s = append(s, n.Path)
		}
		return strings.Join(s, " ")
	}(), ".hidden/garden.md") {
		t.Fatalf("hidden: %+v", f.Names)
	}

	tags := do(agent, "tags", Input{}, "").(TagsResult)
	var got []string
	for _, tc := range tags.Tags {
		got = append(got, tc.Tag+"="+string(rune('0'+tc.Count)))
	}
	if strings.Join(got, " ") != "home=2 home/garden=1" {
		t.Fatalf("tags: %q", got)
	}

	// Search operators (rank).
	r := do(agent, "search", Input{Query: "tag:home", Rank: true}, "").(RankedResult)
	if len(r.Files) != 2 {
		t.Fatalf("tag:home %+v", r.Files)
	}
	r = do(agent, "search", Input{Query: "tag:home/garden", Rank: true}, "").(RankedResult)
	if len(r.Files) != 1 || r.Files[0].Path != "projects/Garden plan.md" {
		t.Fatalf("tag:home/garden %+v", r.Files)
	}
	r = do(agent, "search", Input{Query: "tomatoes path:projects", Rank: true}, "").(RankedResult)
	if len(r.Files) != 1 || r.Files[0].Path != "projects/Garden plan.md" || len(r.Files[0].Lines) == 0 {
		t.Fatalf("path: %+v", r.Files)
	}
	r = do(agent, "search", Input{Query: "file:shop", Rank: true}, "").(RankedResult)
	if len(r.Files) != 1 || r.Files[0].Path != "Shopping.md" {
		t.Fatalf("file: %+v", r.Files)
	}
	r = do(agent, "search", Input{Query: `"in spring"`, Rank: true}, "").(RankedResult)
	if len(r.Files) != 1 || r.Files[0].Lines[0].Text != "Plant tomatoes in spring. #home/garden" {
		t.Fatalf("phrase: %+v", r.Files)
	}
	r = do(agent, "search", Input{Query: `"spring tomatoes"`, Rank: true}, "").(RankedResult)
	if len(r.Files) != 0 {
		t.Fatalf("phrase in wrong order matched: %+v", r.Files)
	}
	o := parseSearchOperators(`path:"my notes" file:x tag:#a "two words" rest`)
	if strings.Join(o.paths, ",") != "my notes" || o.files[0] != "x" || o.tags[0] != "a" || o.phrases[0] != "two words" || o.rest != "two words rest" {
		t.Fatalf("operators: %+v", o)
	}
}

// The links index lives on disk (0.129.0): a new process starts from the
// file instead of reading every note again, and contents the space no
// longer has are dropped when it is written.
func TestLinksStoreOnDisk(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "links", "o-x.json.gz")
	st := &linksStore{file: file}
	facts := parseNote("[[A]] #t [b](b.md)")
	st.put("blob1", &facts)
	st.put("blob2", &noteFacts{Tags: []string{"gone"}})
	if err := st.save(map[string]bool{"blob1": true}); err != nil {
		t.Fatal(err)
	}
	again := &linksStore{file: file}
	got, ok := again.get("blob1")
	if !ok || got.Wiki[0].Name != "A" || got.Tags[0] != "t" || got.Links[0].path != "b.md" || got.Links[0].end != facts.Links[0].end {
		t.Fatalf("reloaded: %+v %v", got, ok)
	}
	if _, ok := again.get("blob2"); ok {
		t.Fatal("pruned content kept")
	}
	// A damaged file is read again from the notes, not trusted.
	if err := os.WriteFile(file, []byte("not gzip"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := (&linksStore{file: file}).get("blob1"); ok {
		t.Fatal("damaged file trusted")
	}
}
