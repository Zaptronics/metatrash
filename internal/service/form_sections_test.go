package service

import (
	"encoding/json"
	"metatrash.com/metatrash/extension"
	"strings"
	"testing"
	"time"
)

func TestFormSections(t *testing.T) {
	const leave = "---\nform: leave\ntitle: Leave request\nsubmitTo: done/\n---\n" +
		"{{section id=request title=\"Request\"}}\n\nFirst day: {{date name=from required}}\n\n" +
		"Reason: {{textarea name=reason}}\n\n" +
		"{{section id=manager title=\"Manager approval\"}}\n\nApproved? {{yesno name=approved required}}\n"
	tpl, err := parseFormTemplate(leave)
	if err != nil {
		t.Fatal(err)
	}
	if len(tpl.Sections) != 2 || tpl.Sections[0].ID != "request" || tpl.Sections[1].Title != "Manager approval" {
		t.Fatalf("sections: %+v", tpl.Sections)
	}
	if got := strings.Join(tpl.sectionFields("request"), ","); got != "from,reason" {
		t.Fatalf("request fields: %s", got)
	}
	if got := strings.Join(tpl.sectionFields("manager"), ","); got != "approved" {
		t.Fatalf("manager fields: %s", got)
	}
	// Filed whole without an extension: the section lines are left out.
	copy := tpl.render(formAnswers{"from": "2026-12-01", "reason": "", "approved": "Yes"}, submission{By: "sam", At: time.Unix(0, 0)})
	if strings.Contains(copy, "{{section") || !strings.Contains(copy, "Approved?") {
		t.Fatalf("copy:\n%s", copy)
	}
	// Only some sections: the manager's text and answer are left out.
	part := tpl.renderSections(formAnswers{"from": "2026-12-01", "reason": "Holiday", "approved": "Yes"}, submission{By: "sam", At: time.Unix(0, 0)}, []string{"request"})
	if strings.Contains(part, "Approved?") || strings.Contains(part, "approved:") || !strings.Contains(part, "Holiday") {
		t.Fatalf("request only:\n%s", part)
	}
	// One section at a time: later required fields don't count, other
	// sections' fields are refused.
	got, problems := tpl.checkSection("request", map[string]json.RawMessage{"from": json.RawMessage(`"2026-12-01"`)}, nil, formContext{Today: "2026-11-29"})
	if len(problems) != 0 || got["from"] != "2026-12-01" || len(got) != 2 {
		t.Fatalf("request: %v %v", got, problems)
	}
	if _, problems := tpl.checkSection("request", map[string]json.RawMessage{"approved": json.RawMessage(`"Yes"`)}, nil, formContext{}); len(problems) == 0 {
		t.Fatal("another section's field accepted")
	}
	if _, problems := tpl.checkSection("manager", map[string]json.RawMessage{}, got, formContext{}); len(problems) != 1 || problems[0].Name != "approved" {
		t.Fatalf("manager without its answer: %v", problems)
	}
	// A form without sections is unchanged.
	plain, err := parseFormTemplate("---\nform: plain\nsubmitTo: done/\n---\nName: {{text name=name}}\n")
	if err != nil || len(plain.Sections) != 0 || plain.Fields[0].Section != "" {
		t.Fatalf("plain: %+v %v", plain, err)
	}

	head := "---\nform: bad\nsubmitTo: done/\n---\n"
	for _, c := range []struct{ body, want string }{
		{"Name: {{text name=name}}\n{{section id=a}}\nX {{text name=x}}\n", "before the first field"},
		{"{{section id=a}} text\nX {{text name=x}}\n", "alone on its line"},
		{"{{section id=A}}\nX {{text name=x}}\n", "lowercase"},
		{"{{section id=a}}\nX {{text name=x}}\n{{section id=a}}\nY {{text name=y}}\n", "two sections"},
		{"{{section id=a}}\n{{section id=b}}\nX {{text name=x}}\n", "section a has no fields"},
		{"{{section id=a colour=red}}\nX {{text name=x}}\n", "does not take colour"},
	} {
		if _, err := parseFormTemplate(head + c.body); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.body, err, c.want)
		}
	}
	quiz := "---\nform: q\nsubmitTo: done/\nquiz: true\npassMark: 50\n---\n{{section id=a}}\nX {{choice name=x answer=Yes}}\n\n- ( ) Yes\n- ( ) No\n"
	if _, err := parseFormTemplate(quiz); err == nil || !strings.Contains(err.Error(), "quiz") {
		t.Errorf("quiz with sections: %v", err)
	}
}

func TestFormsHost(t *testing.T) {
	var host extension.Host = extensionHost{}
	forms, ok := host.(extension.Forms)
	if !ok {
		t.Fatal("the Host doesn't offer Forms")
	}
	const leave = "---\nform: leave\nsubmitTo: done/\nworkflow: leave.workflow.json\n---\n" +
		"{{section id=request}}\nFrom {{date name=from required}}\n\n{{section id=manager}}\nOK {{yesno name=ok required}}\n"
	form, err := forms.ReadForm(leave)
	if err != nil || form.Keys["workflow"] != "leave.workflow.json" || len(form.Sections) != 2 || form.Sections[1].Fields[0].Name != "ok" {
		t.Fatalf("read: %+v %v", form, err)
	}
	got, problems, err := forms.CheckSection(leave, "manager", map[string]json.RawMessage{"ok": json.RawMessage(`"Yes"`)}, map[string]any{"from": "2026-12-01"}, extension.FormSender{Name: "Pat"})
	if err != nil || len(problems) != 0 || got["ok"] != "Yes" || got["from"] != nil {
		t.Fatalf("check: %v %v %v", got, problems, err)
	}
	copy, err := forms.RenderForm(leave, map[string]any{"from": "2026-12-01"}, []string{"request"}, extension.FormCopy{By: "sam", At: time.Unix(0, 0)})
	if err != nil || !strings.Contains(copy, "2026-12-01") || strings.Contains(copy, "OK") {
		t.Fatalf("render: %v\n%s", err, copy)
	}
	if _, err := forms.ReadForm("not a form"); err == nil {
		t.Fatal("a plain file read as a form")
	}
}
