package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// mtsync properties asks for the synced folder's own path in the space and gives
// template paths back relative to the synced folder.
func TestPropertiesCommand(t *testing.T) {
	var asked string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/account/spaces/dave/work/properties" || r.Method != "GET" {
			http.NotFound(w, r)
			return
		}
		asked = r.URL.Query().Get("folder")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"space":"dave/work","folder":"hr/jobs/","templates":["hr/Templates/job.md"],
			"declared":[{"name":"status","type":"choice","options":["open","done"]},{"name":"owner","type":"text","readOnly":true}],
			"used":[{"name":"due","type":"date","count":2}]}`)
	}))
	defer server.Close()
	c := newClient(server.URL, "dave/work/hr", func(context.Context, bool) (string, error) { return "t", nil }, true)
	got, err := c.properties(context.Background(), "jobs/")
	if err != nil {
		t.Fatal(err)
	}
	if asked != "hr/jobs/" || got.Folder != "jobs/" || len(got.Templates) != 1 || got.Templates[0] != "Templates/job.md" {
		t.Fatalf("asked %q, got %+v", asked, got)
	}
	if len(got.Declared) != 2 || got.Declared[0].Options[1] != "done" || !got.Declared[1].ReadOnly || got.Used[0].Count != 2 {
		t.Fatalf("properties: %+v", got)
	}
}
