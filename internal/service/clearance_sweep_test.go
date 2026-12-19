package service

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// The cross-customer sweep (0.146.0): someone with an account, an AI app
// and a Sync connection of their own tries EVERY site API resource and
// EVERY MCP tool against another customer's private space, by its name and
// by its ID. Nothing may come back with that space's text, and nothing may
// touch it at all (the clearance check in TestMain fails the run if a
// request reads the space without passing its door). New resources and
// tools are swept automatically: the lists come from siteResources and
// tools/list, not from this file.
func TestNoRouteReachesAnotherCustomersSpaceAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	defer setClearanceMode("")
	setClearanceMode("enforce")
	const secret = "clearance-sweep-secret-7f3a"
	token := w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	state := w.tool(token, "list", map[string]any{"space": w.ownedName}, "")["state"]
	w.tool(token, "write", map[string]any{"space": w.ownedName, "path": "README.md", "text": "# " + secret + "\n", "ifInState": state}, "")

	// The other customer: the member, signed in, with an app connected to
	// their own space only.
	other := w.member
	session := w.session(other)
	csrf := w.s.accounts.mac("site-api:" + session.Value)
	otherToken := w.connect(other, map[string]string{w.joinID: "read_write"}, "")

	leaked := func(where string, code int, body string) {
		t.Helper()
		if strings.Contains(body, secret) {
			t.Errorf("%s: answered %d with the other customer's text", where, code)
		}
	}

	// Every site API resource, every method it allows, by name and by ID.
	resources := make([]string, 0, len(siteResources))
	for name := range siteResources {
		resources = append(resources, name)
	}
	resources = append(resources, "working", "live")
	tried := map[int]int{}
	sort.Strings(resources)
	for _, target := range []string{w.ownedName, w.ownedID} {
		for _, resource := range resources {
			methods := strings.Split(siteResources[resource], ", ")
			if resource == "working" || resource == "live" {
				methods = []string{"GET", "PUT", "POST", "DELETE"}
			}
			for _, method := range methods {
				// The site API refuses query parameters it doesn't know, so
				// each resource is tried bare and with each common one.
				for _, query := range []string{"", "?path=README.md", "?q=" + secret, "?query=" + secret, "?path=README.md&q=" + secret} {
					path := "/api/v1/site/spaces/" + target + "/" + resource + query
					body := `{"path":"README.md","text":"x","sql":"SELECT 1","query":"` + secret + `","ifInState":"` + asString(state) + `"}`
					if method == "GET" {
						body = ""
					}
					res := siteCall(w, method, path, body, session, csrf)
					tried[res.Code]++
					leaked(method+" "+path, res.Code, res.Body.String())
					if res.Code >= 200 && res.Code < 300 {
						t.Errorf("%s %s on another customer's space: %d %s", method, path, res.Code, trim(res.Body.String()))
					}
				}
			}
		}
	}
	// The sweep must reach the access check: most answers are "not found"
	// (the space, to someone not in it), not "bad request".
	if tried[404] < len(resources) {
		t.Fatalf("the sweep hardly reached the door: %v", tried)
	}

	// The space's own pages and files, and its zip.
	for _, p := range []string{"/spaces/" + w.ownedName + "/README.md?raw", "/spaces/" + w.ownedName + "/README.md", "/spaces/" + w.ownedName + "/?export", "/spaces/" + w.ownedName + "/"} {
		res := siteCall(w, "GET", p, "", session, "")
		leaked("GET "+p, res.Code, res.Body.String())
	}

	// Every MCP tool the other customer's app is offered, aimed at the
	// first customer's space by name and by ID.
	list := w.mcp(otherToken, "tools/list", map[string]any{}, "")
	tools, _ := list.result["tools"].([]any)
	if len(tools) < 10 {
		t.Fatalf("tools/list: %d tools", len(tools))
	}
	mcpTried := 0
	for _, target := range []string{w.ownedName, w.ownedID} {
		for _, item := range tools {
			tool := item.(map[string]any)
			name, _ := tool["name"].(string)
			// Only the arguments the tool takes: unknown ones are refused
			// before the door.
			all := map[string]any{"space": target, "path": "README.md", "paths": []string{"README.md"}, "query": secret, "sql": "SELECT 1", "text": "x", "ifInState": state, "from": "README.md", "to": "moved.md", "since": state}
			schema, _ := tool["inputSchema"].(map[string]any)
			props, _ := schema["properties"].(map[string]any)
			if _, takesSpace := props["space"]; !takesSpace {
				continue
			}
			args := map[string]any{}
			for k := range props {
				if v, ok := all[k]; ok {
					args[k] = v
				}
			}
			mcpTried++
			res := w.mcp(otherToken, "tools/call", map[string]any{"name": name, "arguments": args}, "")
			body, _ := json.Marshal(res.result)
			leaked("tool "+name+" "+target, res.status, string(body))
			if res.status == 200 && !res.isError {
				t.Errorf("tool %s on another customer's space %s succeeded: %s", name, target, trim(string(body)))
			}
		}
	}
	if mcpTried < 10 {
		t.Fatalf("only %d tools take a space", mcpTried)
	}

	// The first customer's own file is untouched.
	got := w.tool(token, "read", map[string]any{"space": w.ownedName, "path": "README.md"}, "")
	if !strings.Contains(readText(got), secret) {
		t.Fatalf("the space changed: %v", got)
	}
	breachAllowed.Store(w.ownedID, true)
	defer breachAllowed.Delete(w.ownedID)
	if _, err := w.s.ownedRepository(w.ownedID).head(withClearance(t.Context())); err == nil {
		t.Fatal("enforce mode let an uncleared request read the space")
	}
}

func trim(s string) string {
	if len(s) > 200 {
		return s[:200] + "..."
	}
	return s
}
