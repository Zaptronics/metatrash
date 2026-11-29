package service

import (
	"encoding/json"
	"fmt"
	"metatrash.com/metatrash/extension"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Form sections (0.108.0). A form template may be split into sections that
// different people complete in turn:
//
//	{{section id=request title="Request"}}
//	First day: {{date name=from required}}
//
//	{{section id=manager title="Manager approval"}}
//	Approved? {{yesno name=approved required}}
//
// The section line holds only the token. Core reads the sections and which
// fields are in each, and leaves the lines out of the filed copy; deciding
// who completes each section is an extension's (Company's workflows). With
// no extension a form with sections is filled in whole, as before. The
// first section line must come before the first field, so every field is in
// a section. Slate's src/forms.js reads the same syntax.

// addSection reads one section line; fields is how many fields come before
// it. It answers what is wrong, or "".
func (t *formTemplate) addSection(body []string, line, start, end int, attrText string, fields int) string {
	if strings.TrimSpace(body[line]) != strings.TrimSpace(body[line][start:end]) {
		return "a {{section}} token must be alone on its line."
	}
	if t.Quiz {
		return "a quiz can't have sections."
	}
	if len(t.Sections) == 0 && fields > 0 {
		return "the first {{section}} line must come before the first field, so every field is in a section."
	}
	attrs, err := parseAttributes(attrText)
	if err != nil {
		return fmt.Sprintf("{{section}}: %v.", err)
	}
	for key := range attrs {
		if key != "id" && key != "title" {
			return fmt.Sprintf("{{section}} does not take %s; it takes id and title.", key)
		}
	}
	sec := formSection{ID: attrs["id"], Title: attrs["title"], line: line}
	if !sectionIDPattern.MatchString(sec.ID) {
		return "every section needs an id of lowercase letters, digits and hyphens starting with a letter, such as id=manager."
	}
	for _, other := range t.Sections {
		if other.ID == sec.ID {
			return "two sections have the id " + sec.ID + "."
		}
	}
	if utf8.RuneCountInString(sec.Title) > maxFormTitle || strings.ContainsFunc(sec.Title, unicode.IsControl) {
		return fmt.Sprintf("a section's title is limited to %d characters.", maxFormTitle)
	}
	if len(t.Sections) == maxFormSections {
		return fmt.Sprintf("a form can have at most %d sections.", maxFormSections)
	}
	t.Sections = append(t.Sections, sec)
	return ""
}

// placeFields puts each field in the section it follows and checks that
// every section has a field. A show-if already names only a field asked
// before it (readShowIf), so never one in a later section.
func (t *formTemplate) placeFields() error {
	if len(t.Sections) == 0 {
		return nil
	}
	counts := map[string]int{}
	for i := range t.Fields {
		f := &t.Fields[i]
		for _, sec := range t.Sections {
			if sec.line < f.line {
				f.Section = sec.ID
			}
		}
		counts[f.Section]++
	}
	for _, sec := range t.Sections {
		if counts[sec.ID] == 0 {
			return formError(fmt.Sprintf("line %d: section %s has no fields.", sec.line+1, sec.ID))
		}
	}
	return nil
}

// sectionFields lists the names of the fields in section id.
func (t formTemplate) sectionFields(id string) []string {
	var names []string
	for _, f := range t.Fields {
		if f.Section == id {
			names = append(names, f.Name)
		}
	}
	return names
}

// sectionLines marks the lines render leaves out: every section line, and
// with only set, every line of a section not in it.
func (t formTemplate) sectionLines() map[int]bool {
	out := map[int]bool{}
	for k, sec := range t.Sections {
		out[sec.line] = true
		if t.only == nil || t.only[sec.ID] {
			continue
		}
		end := len(t.body)
		if k+1 < len(t.Sections) {
			end = t.Sections[k+1].line
		}
		for i := sec.line; i < end; i++ {
			out[i] = true
		}
	}
	return out
}

// renderSections renders the filed copy with only the sections in show:
// their text and their answers. With show nil it is render.
func (t formTemplate) renderSections(answers formAnswers, sub submission, show []string) string {
	if show != nil {
		t.only = map[string]bool{}
		for _, id := range show {
			t.only[id] = true
		}
	}
	return t.render(answers, sub)
}

// checkSection checks the answers to one section's fields for the sender c.
// earlier holds the answers already given in earlier sections, which a
// show-if may look at; they were checked when given. Only the section's own
// answers are returned, and only its own fields' problems.
func (t formTemplate) checkSection(id string, raw map[string]json.RawMessage, earlier formAnswers, c formContext) (formAnswers, []FieldError) {
	mine := map[string]bool{}
	for _, name := range t.sectionFields(id) {
		mine[name] = true
	}
	var problems []FieldError
	all := map[string]json.RawMessage{}
	for name, value := range earlier {
		if !mine[name] {
			b, _ := json.Marshal(value)
			all[name] = b
		}
	}
	for name, value := range raw {
		if !mine[name] {
			problems = append(problems, FieldError{name, "This field is not in this section."})
			continue
		}
		all[name] = value
	}
	if len(mine) == 0 {
		return nil, append(problems, FieldError{"", "This form has no section " + id + "."})
	}
	checked, found := t.checkAnswersFor(all, c)
	for _, p := range found {
		if mine[p.Name] {
			problems = append(problems, p)
		}
	}
	out := formAnswers{}
	for name, value := range checked {
		if mine[name] {
			out[name] = value
		}
	}
	return out, problems
}

// ReadForm is extension.Forms (0.108.0).
func (h extensionHost) ReadForm(text string) (extension.Form, error) {
	t, err := parseFormTemplate(text)
	if err != nil {
		return extension.Form{}, err
	}
	keys, _ := splitFrontMatter(text)
	out := extension.Form{Name: t.Form, Title: t.Title, SubmitTo: t.SubmitTo, Keys: keys}
	for _, sec := range t.Sections {
		s := extension.FormSection{ID: sec.ID, Title: sec.Title}
		for _, f := range t.Fields {
			if f.Section == sec.ID {
				s.Fields = append(s.Fields, extension.FormField{Name: f.Name, Type: f.Type, Label: f.Label, Required: f.Required})
			}
		}
		out.Sections = append(out.Sections, s)
	}
	return out, nil
}

// CheckSection is extension.Forms (0.108.0).
func (h extensionHost) CheckSection(text, section string, answers map[string]json.RawMessage, earlier map[string]any, sender extension.FormSender) (map[string]any, []extension.FormFieldError, error) {
	t, err := parseFormTemplate(text)
	if err != nil {
		return nil, nil, err
	}
	got, problems := t.checkSection(section, answers, earlier, formContext{Today: sender.Today, Now: sender.Now, Name: sender.Name, Email: sender.Email})
	var out []extension.FormFieldError
	for _, p := range problems {
		out = append(out, extension.FormFieldError{Name: p.Name, Message: p.Message})
	}
	return got, out, nil
}

// RenderForm is extension.Forms (0.108.0).
func (h extensionHost) RenderForm(text string, answers map[string]any, show []string, copy extension.FormCopy) (string, error) {
	t, err := parseFormTemplate(text)
	if err != nil {
		return "", err
	}
	return t.renderSections(answers, submission{Template: copy.Template, Revision: copy.Revision, By: copy.By, At: copy.At, Status: copy.Status}, show), nil
}
