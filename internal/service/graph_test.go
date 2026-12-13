package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"testing"
)

type graphFixture struct {
	Files map[string]string `json:"files"`
	Cases []struct {
		Prefix  string   `json:"prefix"`
		Hidden  bool     `json:"hidden"`
		Nodes   []string `json:"nodes"`
		Missing []string `json:"missing"`
		Edges   []string `json:"edges"`
	} `json:"cases"`
}

// The shared graph fixture (testdata/graph.json): the desktop (Rust) must
// draw the same dots and lines as the website.
func TestGraphFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/graph.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx graphFixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	_, _, do := folderFilesHarness(t)
	agent := context.Background()
	paths := make([]string, 0, len(fx.Files))
	for p := range fx.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		text := fx.Files[p]
		if text == "" {
			text = "picture"
		}
		do(agent, "write", Input{Path: p, Text: &text}, "")
	}
	for _, c := range fx.Cases {
		g := do(agent, "graph", Input{Prefix: c.Prefix, Hidden: c.Hidden}, "").(GraphResult)
		var nodes, missing, edges []string
		for _, n := range g.Nodes {
			nodes = append(nodes, n.ID)
			if n.Missing {
				missing = append(missing, n.ID)
			}
		}
		for _, e := range g.Edges {
			edges = append(edges, fmt.Sprintf("%s>%s=%d", e.From, e.To, e.Links))
		}
		sort.Strings(edges)
		want := append([]string(nil), c.Edges...)
		sort.Strings(want)
		if !reflect.DeepEqual(nodes, c.Nodes) || !reflect.DeepEqual(missing, c.Missing) || !reflect.DeepEqual(edges, want) {
			t.Errorf("prefix %q hidden %v:\n nodes %q\n want  %q\n missing %q\n edges %q\n want  %q", c.Prefix, c.Hidden, nodes, c.Nodes, missing, edges, want)
		}
	}
}
