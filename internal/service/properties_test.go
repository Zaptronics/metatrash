package service

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	metatrash "metatrash.com/metatrash"
)

// propertiesFixture is testdata/properties.json, shared with Slate
// (properties.js) and Slate Viewer's desktop app (properties.rs).
type propertiesFixture struct {
	Specs []struct {
		Name string        `json:"name"`
		Spec string        `json:"spec"`
		Want *PropertySpec `json:"want"`
	} `json:"specs"`
	Templates []struct {
		Text string         `json:"text"`
		Want []PropertySpec `json:"want"`
	} `json:"templates"`
	Strip []struct {
		In   string `json:"in"`
		Want string `json:"want"`
	} `json:"strip"`
	Infer []struct {
		Values [][]string `json:"values"`
		Want   string     `json:"want"`
	} `json:"infer"`
	Info []struct {
		About     string            `json:"about"`
		Templates []string          `json:"templates"`
		Notes     map[string]string `json:"notes"`
		Want      struct {
			Declared []PropertySpec `json:"declared"`
			Used     []PropertyUse  `json:"used"`
		} `json:"want"`
	} `json:"info"`
}

func loadPropertiesFixture(t *testing.T) propertiesFixture {
	t.Helper()
	b, err := os.ReadFile("testdata/properties.json")
	if err != nil {
		t.Fatal(err)
	}
	var f propertiesFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPropertiesFixture(t *testing.T) {
	f := loadPropertiesFixture(t)
	for _, c := range f.Specs {
		got, ok := parsePropertySpec(c.Name, c.Spec)
		if c.Want == nil {
			if ok {
				t.Errorf("spec %q %q: got %+v, want none", c.Name, c.Spec, got)
			}
			continue
		}
		if !ok || !reflect.DeepEqual(got, *c.Want) {
			t.Errorf("spec %q %q: got %+v (%v), want %+v", c.Name, c.Spec, got, ok, *c.Want)
		}
	}
	for _, c := range f.Templates {
		if got := templateProperties(c.Text); !reflect.DeepEqual(got, c.Want) {
			t.Errorf("template %q: got %+v, want %+v", c.Text, got, c.Want)
		}
	}
	for _, c := range f.Strip {
		if got := stripTemplateKeys(c.In); got != c.Want {
			t.Errorf("strip %q: got %q, want %q", c.In, got, c.Want)
		}
	}
	for _, c := range f.Infer {
		if got := inferPropertyType(c.Values); got != c.Want {
			t.Errorf("infer %q: got %q, want %q", c.Values, got, c.Want)
		}
	}
	for _, c := range f.Info {
		declared, used := buildProperties(c.Templates, c.Notes)
		if !reflect.DeepEqual(declared, c.Want.Declared) {
			t.Errorf("%s declared: got %+v, want %+v", c.About, declared, c.Want.Declared)
		}
		if !reflect.DeepEqual(used, c.Want.Used) {
			t.Errorf("%s used: got %+v, want %+v", c.About, used, c.Want.Used)
		}
	}
}

func TestPropertiesOverREST(t *testing.T) {
	s := openPublicTestService(t)
	h, err := s.Handler(metatrash.ToolSchema, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, url string, payload []byte) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest(method, url, bytes.NewReader(payload))
		r.RemoteAddr = "127.0.0.1:1"
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	write := func(p, text string) {
		t.Helper()
		_, list := call("GET", "/api/v1/spaces/public/files?limit=1", nil)
		body, _ := json.Marshal(map[string]any{"text": text, "ifInState": list["state"]})
		if code, out := call("PUT", "/api/v1/spaces/public/file?path="+p, body); code != 201 && code != 200 {
			t.Fatalf("write %s: %d %v", p, code, out)
		}
	}
	write("Templates/job.md", "---\nnewName: Job\nproperties:\n  status: choice open | done\n  due: date\n---\n# Job\n")
	// The folder's settings repeat the top's (its locks can't be dropped by a program) and name the template.
	_, root := call("GET", "/api/v1/spaces/public/file?path=.metatrash.json", nil)
	var settings map[string]any
	_ = json.Unmarshal([]byte(root["file"].(map[string]any)["text"].(string)), &settings)
	settings["defaultTemplate"] = "/Templates/job.md"
	settings["inherit"] = true
	delete(settings, "children")
	delete(settings, "purpose")
	b, _ := json.Marshal(settings)
	write("Jobs/.metatrash.json", string(b))
	write("Jobs/A.md", "---\nstatus: open\ndue: 2026-12-20\n---\n")
	write("Jobs/B.md", "---\nstatus: done\n---\n")
	code, out := call("GET", "/api/v1/spaces/public/properties?folder=Jobs/", nil)
	if code != 200 {
		t.Fatalf("properties: %d %v", code, out)
	}
	declared, _ := out["declared"].([]any)
	if len(declared) != 2 || declared[0].(map[string]any)["type"] != "choice" {
		t.Fatalf("declared: %v", out)
	}
	used, _ := out["used"].([]any)
	if len(used) == 0 || used[0].(map[string]any)["name"] != "status" || used[0].(map[string]any)["count"] != float64(2) {
		t.Fatalf("used: %v", out)
	}
	if code, out := call("GET", "/api/v1/spaces/public/properties?folder=../", nil); code != 400 {
		t.Fatalf("a folder outside: %d %v", code, out)
	}
	// A note made from the template leaves its types out.
	_, list := call("GET", "/api/v1/spaces/public/files?limit=1", nil)
	body, _ := json.Marshal(map[string]any{"folder": "Jobs/", "ifInState": list["state"]})
	if code, out := call("POST", "/api/v1/spaces/public/from-template", body); code != 201 {
		t.Fatalf("from-template: %d %v", code, out)
	}
	_, file := call("GET", "/api/v1/spaces/public/file?path=Jobs/Job.md", nil)
	text, _ := file["file"].(map[string]any)["text"].(string)
	if text != "# Job\n" {
		t.Fatalf("new file: %q", text)
	}
}
