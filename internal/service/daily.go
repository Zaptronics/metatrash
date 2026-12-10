package service

import (
	"context"
	"io"
	"mime"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Today's note (0.130.0, Obsidian release C): one dated note a day,
// Daily/2026-12-10.md, never moved or archived. POST .../today with
// {"folder": "Daily/", "today"?, "now"?} answers with the day's note,
// making it first when it isn't there yet:
//
//   - its text is the folder's default template (defaultTemplate in the
//     folder's settings, as New File uses; a form template is refused),
//     filled in as New from Template fills it; without one, a heading with
//     the date, a To do list and a Notes heading;
//   - unfinished to-dos (- [ ] lines) of the newest earlier daily note in the
//     folder are copied in where the text says {{@todos}}, or under a
//     "Carried over" heading at the end. The earlier note is left as it is.
//
// The name is always the day as YYYY-MM-DD. The Slate Viewer website chooses
// the folder (the person's own setting, Daily/ by default) and the space (the
// person's solo space when they have one, as Collumii's Private space). The
// desktop app does the same in daily.ts: keep the two in step
// (testdata/daily.json runs in both).

// dailyNoteName matches a daily note's file name.
var dailyNoteName = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\.md$`)

// todoLine matches a Markdown task line: indent, marker, box, text.
var todoLine = regexp.MustCompile(`^([ \t]*)([-*+]|\d+[.)]) \[([ xX])\][ \t]+(.*)$`)

// todosPlaceholder is where carried-over to-dos go in a daily template.
var todosPlaceholder = regexp.MustCompile(`(?m)^[ \t]*\{\{\s*@todos\s*\}\}[ \t]*\r?$`)

// defaultDailyText is a daily note's text when the folder has no default
// template.
const defaultDailyText = "# {{@today:dddd D MMMM YYYY}}\n\n## To do\n\n{{@todos}}\n\n## Notes\n\n"

type todayRequest struct {
	Folder string `json:"folder"`
	Today  string `json:"today,omitempty"`
	Now    string `json:"now,omitempty"`
}

// TodayResult is the day's note: where it is, whether this call made it,
// and how many to-dos it carried over from which note.
type TodayResult struct {
	Space    string `json:"space"`
	Path     string `json:"path"`
	Created  bool   `json:"created"`
	Carried  int    `json:"carried"`
	From     string `json:"from,omitempty"`
	NewState string `json:"newState,omitempty"`
}

// unfinishedTodos returns the open to-do lines of a note, outside fenced
// code: each with the indent it had under a carried parent, otherwise moved
// to the left edge, so a list nested under a finished item stays a list.
func unfinishedTodos(text string) []string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := []string{}
	fence := ""
	// The indents of the open items carried so far, outermost first, and
	// how far each moved left.
	type parent struct{ indent, shift int }
	stack := []parent{}
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[:3]
			if fence == "" {
				fence = marker
			} else if fence == marker {
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		m := todoLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		indent := len(strings.ReplaceAll(m[1], "\t", "    "))
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		if m[3] != " " || strings.TrimSpace(m[4]) == "" {
			continue
		}
		shift := indent
		if len(stack) > 0 {
			shift = stack[len(stack)-1].shift
		}
		stack = append(stack, parent{indent, shift})
		out = append(out, strings.Repeat(" ", indent-shift)+m[2]+" [ ] "+strings.TrimRight(m[4], " \t"))
	}
	return out
}

// dailyText is a new daily note's text: base (a filled-in template, or
// defaultDailyText filled in when base is "" and own is false) with the to-dos
// carried in. It returns how many were carried; to-dos the text already
// has are left out.
func dailyText(base string, values templateValues, own bool, todos []string) (string, int) {
	if !own {
		base = values.fill(defaultDailyText)
	}
	have := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(base, "\r\n", "\n"), "\n") {
		if m := todoLine.FindStringSubmatch(line); m != nil {
			have[strings.TrimSpace(m[4])] = true
		}
	}
	kept := []string{}
	for _, todo := range todos {
		text := strings.TrimSpace(todoLine.FindStringSubmatch(todo)[4])
		if !have[text] {
			kept = append(kept, todo)
		}
	}
	nl := "\n"
	if strings.Contains(base, "\r\n") {
		nl = "\r\n"
	}
	block := strings.Join(kept, nl)
	if todosPlaceholder.MatchString(base) {
		if block == "" && !own {
			block = "- [ ] "
		}
		replaced := false
		base = todosPlaceholder.ReplaceAllStringFunc(base, func(m string) string {
			cr := ""
			if strings.HasSuffix(m, "\r") {
				cr = "\r"
			}
			if replaced {
				return cr
			}
			replaced = true
			return block + cr
		})
		if block == "" {
			base = collapseBlankLines(base)
		}
		return base, len(kept)
	}
	if len(kept) == 0 {
		return base, 0
	}
	base = strings.TrimRight(base, " \t\r\n")
	if base != "" {
		base += nl + nl
	}
	return base + "## Carried over" + nl + nl + block + nl, len(kept)
}

// collapseBlankLines turns runs of three or more line breaks into two, left
// where an empty {{@todos}} line was.
func collapseBlankLines(text string) string {
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	for strings.Contains(text, "\r\n\r\n\r\n") {
		text = strings.ReplaceAll(text, "\r\n\r\n\r\n", "\r\n\r\n")
	}
	return text
}

// previousDailyNote is the newest daily note in folder dated before today,
// or "".
func previousDailyNote(files map[string]record, folder, today string) string {
	names := []string{}
	for p := range files {
		rest, ok := strings.CutPrefix(p, folder)
		if !ok || strings.Contains(rest, "/") {
			continue
		}
		if m := dailyNoteName.FindStringSubmatch(rest); m != nil && m[1] < today {
			names = append(names, rest)
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return folder + names[len(names)-1]
}

// openToday answers with today's note in folder, making it when it is missing.
func (s *Service) openToday(ctx context.Context, r *repository, space string, in todayRequest) (TodayResult, error) {
	if in.Folder != "" && (!strings.HasSuffix(in.Folder, "/") || !validPath(strings.TrimSuffix(in.Folder, "/"))) {
		return TodayResult{}, invalid("folder is a folder of this space ending in /, such as Daily/, or \"\" for the top of the space.")
	}
	var values templateValues
	values.Name, values.Email = s.templatePerson(ctx)
	values.Today, values.Now = s.templateClock(ctx, r, in.Today, in.Now, s.now().UTC())
	dest := in.Folder + values.Today + ".md"
	value, err := s.queued(ctx, r, func() (any, error) {
		state, files, err := r.snapshot(ctx, "")
		if err != nil {
			return nil, err
		}
		if _, ok := files[dest]; ok {
			return TodayResult{Space: space, Path: dest}, nil
		}
		t, err := r.templatesOf(ctx, files, in.Folder)
		if err != nil {
			return nil, err
		}
		base, own := "", false
		if t.Default != "" {
			f, ok := files[t.Default]
			if !ok || !strings.HasSuffix(strings.ToLower(t.Default), ".md") || f.Virtual != nil || f.Record != nil {
				return nil, problem(404, "template_not_found", t.Default+", the daily notes folder's default template, is not a Markdown file in this space.")
			}
			b, err := r.blob(ctx, f.Blob)
			if err != nil {
				return nil, err
			}
			if isFormTemplate(string(b)) {
				return nil, problem(400, "form_template", t.Default+" is a form, so daily notes can't start from it: name another defaultTemplate for "+in.Folder+".")
			}
			values.Title = values.Today
			base, own = values.fill(stripTemplateKeys(string(b))), true
		} else {
			values.Title = values.Today
		}
		from := previousDailyNote(files, in.Folder, values.Today)
		todos := []string{}
		if from != "" {
			if f := files[from]; f.Virtual == nil && f.Record == nil {
				b, err := r.blob(ctx, f.Blob)
				if err != nil {
					return nil, err
				}
				todos = unfinishedTodos(string(b))
			}
		}
		text, carried := dailyText(base, values, own, todos)
		if carried == 0 {
			from = ""
		}
		if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return nil, invalid("The daily note's text must be UTF-8 without NUL.")
		}
		if int64(len(text)) > r.limits.MaxFileBytes {
			return nil, problem(413, "payload_too_large", "The daily note would be larger than a file can be.")
		}
		written, err := s.mutate(ctx, r, space, "write", Input{Path: dest, Text: &text, IfInState: state, CreateOnly: true})
		if err != nil {
			return nil, err
		}
		w := written.(WriteResult)
		return TodayResult{Space: space, Path: dest, Created: true, Carried: carried, From: from, NewState: w.NewState}, nil
	})
	if err != nil {
		return TodayResult{}, err
	}
	return value.(TodayResult), nil
}

// serveToday handles POST .../today.
func (h *httpAdapter) serveToday(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		sendError(w, problem(415, "invalid_request", "Use application/json."))
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		sendError(w, problem(413, "payload_too_large", "Request exceeds the byte limit."))
		return
	}
	var body todayRequest
	if !validUnicodeJSON(b) || noDuplicateKeys(b) != nil || strictJSON(b, &body) != nil {
		sendError(w, invalid(`Send {"folder": "Daily/"}, and optionally "today" and "now" (the person's local date and time).`))
		return
	}
	value, err := h.service.openToday(r.Context(), repo, space, body)
	if err != nil {
		sendError(w, err)
		return
	}
	code := 200
	if value.Created {
		code = 201
	}
	sendJSON(w, code, value)
}
