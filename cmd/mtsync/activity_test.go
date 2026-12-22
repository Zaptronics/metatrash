package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// mtsync activity keeps what is under the synced folder, with paths relative
// to it (0.154.0).
func TestActivityCommand(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/account/spaces/dave/work/activity" || r.Method != "GET" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"space":"dave/work","items":[
			{"kind":"agent","path":"hr/inbox/a.md","folder":"hr/inbox/","state":"failed","message":"x","job":"j1","hint":"Top it up."},
			{"kind":"file","path":"hr/logo.png","state":"failed","message":"lost"},
			{"kind":"conversion","path":"other/b.pdf","state":"converting","message":"y"}]}`)
	}))
	defer server.Close()
	c := newClient(server.URL, "dave/work/hr", func(context.Context, bool) (string, error) { return "t", nil }, true)
	got, err := c.activity(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Items[0].Path != "inbox/a.md" || got.Items[0].Folder != "inbox/" || got.Items[0].Hint != "Top it up." || got.Items[1].Path != "logo.png" {
		t.Fatalf("%+v", got.Items)
	}
}
