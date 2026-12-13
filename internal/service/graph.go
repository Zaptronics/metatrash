package service

import (
	"context"
	"sort"
	"strings"
)

// The graph (0.141.0, Obsidian release H): every note of a space as a dot and
// every link between notes as a line, from the links index (links.go,
// note_facts.go), so it works with the search index off too.
//
// GET .../graph answers the notes (Markdown files, sorted by path), then the
// other files the notes link to (pictures, PDFs) and the wiki links that find
// nothing yet (id "?" + lower-case name), sorted by id, with the links
// between them. Folders' AGENTS.md are left out. prefix= keeps the dots inside one folder; hidden=true
// takes hidden files too, as find and tags do. The Viewer draws it (whole
// space, or around the open note); the desktop app has the same answer from
// the folder (src-tauri/src/notes.rs graph).

// GraphNode is one dot: a file of the space, or (Missing) a wiki link's name
// that finds no file yet.
type GraphNode struct {
	ID string `json:"id"`
	// Path is the file; empty for a missing note.
	Path string `json:"path,omitempty"`
	// Name is what a missing wiki link asked for.
	Name    string   `json:"name,omitempty"`
	Missing bool     `json:"missing,omitempty"`
	Note    bool     `json:"note,omitempty"` // a Markdown note (else an attachment or missing)
	Tags    []string `json:"tags,omitempty"`
	// Links counts the lines touching the dot, both ways (its size).
	Links int `json:"links"`
}

// GraphEdge is one line: from links to to (ids), Links times.
type GraphEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Links int    `json:"links"`
}

// GraphResult answers GET .../graph.
type GraphResult struct {
	Space     string      `json:"space"`
	State     string      `json:"state"`
	Prefix    string      `json:"prefix,omitempty"`
	Nodes     []GraphNode `json:"nodes"`
	Edges     []GraphEdge `json:"edges"`
	Truncated bool        `json:"truncated,omitempty"`
}

const graphMaxNodes = 5000

func (s *Service) graph(ctx context.Context, r *repository, space string, in Input) (any, error) {
	prefix := strings.Trim(in.Prefix, "/")
	if prefix != "" && !validPath(prefix) {
		return nil, invalid("Invalid prefix.")
	}
	state, files, err := r.snapshot(ctx, "")
	if err != nil {
		return nil, err
	}
	facts, err := r.spaceFacts(ctx, files)
	if err != nil {
		return nil, err
	}
	resolver := spaceResolver(files, facts)
	inside := func(p string) bool {
		// Folders' AGENTS.md are instructions for agents, not notes.
		if isAgentsFile(p) || !in.Hidden && hiddenPath(p) {
			return false
		}
		return prefix == "" || strings.HasPrefix(p, prefix+"/")
	}
	result := GraphResult{Space: space, State: state, Prefix: prefix, Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	nodes := map[string]*GraphNode{}
	var order []string
	node := func(id string, n GraphNode) *GraphNode {
		if o, ok := nodes[id]; ok {
			return o
		}
		n.ID = id
		nodes[id] = &n
		order = append(order, id)
		return &n
	}
	paths := make([]string, 0, len(facts))
	for p := range facts {
		if inside(p) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	for _, p := range paths {
		node(p, GraphNode{Path: p, Note: true, Tags: uniqueFold(facts[p].Tags)})
	}
	edges := map[[2]string]int{}
	var edgeOrder [][2]string
	link := func(from, to string) {
		if from == to {
			return
		}
		k := [2]string{from, to}
		if _, ok := edges[k]; !ok {
			edgeOrder = append(edgeOrder, k)
		}
		edges[k]++
	}
	for _, p := range paths {
		f := facts[p]
		folder := fileFolder(p)
		for _, l := range f.Links {
			target, isFolder, ok := resolveLink(folder, l.path)
			if !ok || isFolder {
				continue
			}
			if _, exists := files[target]; !exists || !inside(target) {
				continue
			}
			if _, isNote := facts[target]; !isNote {
				node(target, GraphNode{Path: target})
			}
			link(p, target)
		}
		for _, l := range f.Wiki {
			if target := resolver.resolve(l.Name, folder); target != "" {
				if !inside(target) {
					continue
				}
				if _, isNote := facts[target]; !isNote {
					node(target, GraphNode{Path: target})
				}
				link(p, target)
				continue
			}
			name := strings.TrimSpace(l.Name)
			if name == "" {
				continue
			}
			id := "?" + strings.ToLower(name)
			node(id, GraphNode{Name: name, Missing: true})
			link(p, id)
		}
	}
	// Notes by path first, then attachments and missing notes by id.
	notes := len(paths)
	sort.Strings(order[notes:])
	if len(order) > graphMaxNodes {
		// Keep the notes with the most links.
		count := map[string]int{}
		for k, n := range edges {
			count[k[0]] += n
			count[k[1]] += n
		}
		sort.SliceStable(order, func(i, j int) bool { return count[order[i]] > count[order[j]] })
		keep := map[string]bool{}
		for _, id := range order[:graphMaxNodes] {
			keep[id] = true
		}
		order = order[:graphMaxNodes]
		sort.SliceStable(order, func(i, j int) bool {
			ni, nj := nodes[order[i]].Note, nodes[order[j]].Note
			if ni != nj {
				return ni
			}
			return order[i] < order[j]
		})
		kept := edgeOrder[:0]
		for _, k := range edgeOrder {
			if keep[k[0]] && keep[k[1]] {
				kept = append(kept, k)
			}
		}
		edgeOrder = kept
		result.Truncated = true
	}
	for _, k := range edgeOrder {
		n := edges[k]
		nodes[k[0]].Links += n
		nodes[k[1]].Links += n
		result.Edges = append(result.Edges, GraphEdge{From: k[0], To: k[1], Links: n})
	}
	for _, id := range order {
		result.Nodes = append(result.Nodes, *nodes[id])
	}
	return result, nil
}
