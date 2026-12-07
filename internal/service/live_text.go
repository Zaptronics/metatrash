package service

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf16"
)

// Text helpers for live editing (0.123.0, live_documents.go): CodeMirror's
// change sets, a line diff that makes them, and a three-way line merge.
//
// The editor counts positions in UTF-16 code units and sees lines joined
// by "\n", so a live document keeps its text as UTF-16 with "\n" lines; a
// file that had "\r\n" gets them back when it is committed.

// liveDoc is a document's text in UTF-16 code units.
type liveDoc []uint16

func newLiveDoc(text string) liveDoc { return liveDoc(utf16.Encode([]rune(text))) }

func (d liveDoc) String() string { return string(utf16.Decode(d)) }

var errBadChanges = errors.New("bad changes")

// applyChanges applies a change set in CodeMirror's JSON form
// (ChangeSet.toJSON): a list whose items are a number (keep that many
// units), [n] (delete n) or [n, "line", "line"...] (replace n with the
// lines joined by "\n"). The kept and deleted lengths must add up to the
// document's length.
func applyChanges(d liveDoc, raw json.RawMessage) (liveDoc, error) {
	var parts []json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil {
		return nil, errBadChanges
	}
	out := make(liveDoc, 0, len(d))
	pos := 0
	for _, part := range parts {
		var keep int
		if err := json.Unmarshal(part, &keep); err == nil {
			if keep < 0 || pos+keep > len(d) {
				return nil, errBadChanges
			}
			out = append(out, d[pos:pos+keep]...)
			pos += keep
			continue
		}
		var items []json.RawMessage
		if err := json.Unmarshal(part, &items); err != nil || len(items) == 0 {
			return nil, errBadChanges
		}
		var del int
		if err := json.Unmarshal(items[0], &del); err != nil || del < 0 || pos+del > len(d) {
			return nil, errBadChanges
		}
		pos += del
		if len(items) > 1 {
			lines := make([]string, len(items)-1)
			for i, item := range items[1:] {
				if err := json.Unmarshal(item, &lines[i]); err != nil {
					return nil, errBadChanges
				}
			}
			out = append(out, newLiveDoc(strings.Join(lines, "\n"))...)
		}
	}
	if pos != len(d) {
		return nil, errBadChanges
	}
	return out, nil
}

// changesJSON is the change set that turns from into to, one replacement
// per changed run of lines (so a cursor outside them stays where it was).
func changesJSON(from, to string) json.RawMessage {
	parts := []any{}
	keep := 0
	flush := func() {
		if keep > 0 {
			parts = append(parts, keep)
			keep = 0
		}
	}
	for _, h := range lineHunks(splitLines(from), splitLines(to)) {
		if h.same {
			keep += len(newLiveDoc(h.oldText))
			continue
		}
		// Within a changed run, keep what the two sides start and end
		// with alike, so an edit inside one line replaces only that.
		a, b := newLiveDoc(h.oldText), newLiveDoc(h.newText)
		p := 0
		for p < len(a) && p < len(b) && a[p] == b[p] {
			p++
		}
		s := 0
		for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
			s++
		}
		keep += p
		flush()
		item := []any{len(a) - p - s}
		if ins := b[p : len(b)-s]; len(ins) > 0 {
			for _, line := range strings.Split(ins.String(), "\n") {
				item = append(item, line)
			}
		}
		parts = append(parts, item)
		keep += s
	}
	flush()
	b, _ := json.Marshal(parts)
	return b
}

type lineHunk struct {
	same             bool
	oldStart, oldEnd int // lines of the old text
	oldText, newText string
}

// lineHunks diffs two lists of lines: runs that are the same and runs that
// changed, in order. Lines common to both ends are matched first; the rest
// by longest common subsequence, or as one change when that would take too
// much memory.
func lineHunks(a, b []string) []lineHunk {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	type op struct {
		same bool
		i, j int
	}
	var ops []op // over the middle part
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	if len(ma)*len(mb) <= 4_000_000 {
		n, m := len(ma), len(mb)
		lcs := make([][]int32, n+1)
		for i := range lcs {
			lcs[i] = make([]int32, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if ma[i] == mb[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else {
					lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && ma[i] == mb[j]:
				ops = append(ops, op{true, i, j})
				i, j = i+1, j+1
			case j < m && (i == n || lcs[i][j+1] >= lcs[i+1][j]):
				ops = append(ops, op{false, -1, j})
				j++
			default:
				ops = append(ops, op{false, i, -1})
				i++
			}
		}
	} else {
		for i := range ma {
			ops = append(ops, op{false, i, -1})
		}
		for j := range mb {
			ops = append(ops, op{false, -1, j})
		}
	}
	var out []lineHunk
	add := func(same bool, oldLine int, oldText, newText string) {
		if n := len(out); n > 0 && out[n-1].same == same {
			out[n-1].oldText += oldText
			out[n-1].newText += newText
			if oldText != "" {
				out[n-1].oldEnd = oldLine + 1
			}
			return
		}
		h := lineHunk{same: same, oldStart: oldLine, oldEnd: oldLine, oldText: oldText, newText: newText}
		if oldText != "" {
			h.oldEnd = oldLine + 1
		}
		out = append(out, h)
	}
	for i := 0; i < pre; i++ {
		add(true, i, a[i], a[i])
	}
	// The old line where the next change starts, for insertions.
	at := pre
	for _, o := range ops {
		switch {
		case o.same:
			add(true, pre+o.i, ma[o.i], ma[o.i])
			at = pre + o.i + 1
		case o.i >= 0:
			add(false, pre+o.i, ma[o.i], "")
			at = pre + o.i + 1
		default:
			add(false, at, "", mb[o.j])
			if n := len(out); out[n-1].oldText == "" {
				out[n-1].oldStart, out[n-1].oldEnd = at, at
			}
		}
	}
	for i := len(a) - suf; i < len(a); i++ {
		add(true, i, a[i], a[i])
	}
	return out
}

// merge3 merges two texts changed from the same base, line by line: a
// change only one side made is taken; the same change on both is taken
// once. Changes that overlap or touch differently are a clash: merge3
// answers false.
func merge3(base, mine, theirs string) (string, bool) {
	if mine == theirs || theirs == base {
		return mine, true
	}
	if mine == base {
		return theirs, true
	}
	baseLines := splitLines(base)
	type change struct {
		start, end int // base lines replaced
		text       string
	}
	changes := func(other string) []change {
		var out []change
		for _, h := range lineHunks(baseLines, splitLines(other)) {
			if !h.same {
				out = append(out, change{h.oldStart, h.oldEnd, h.newText})
			}
		}
		return out
	}
	cm, ct := changes(mine), changes(theirs)
	var b strings.Builder
	line, i, j := 0, 0, 0
	emit := func(c change) {
		for ; line < c.start; line++ {
			b.WriteString(baseLines[line])
		}
		b.WriteString(c.text)
		line = c.end
	}
	for i < len(cm) || j < len(ct) {
		switch {
		case j == len(ct) || i < len(cm) && cm[i].end < ct[j].start || i < len(cm) && cm[i].end == ct[j].start && cm[i].start < cm[i].end && ct[j].start < ct[j].end:
			emit(cm[i])
			i++
		case i == len(cm) || ct[j].end < cm[i].start || ct[j].end == cm[i].start && cm[i].start < cm[i].end && ct[j].start < ct[j].end:
			emit(ct[j])
			j++
		case cm[i] == ct[j]:
			emit(cm[i])
			i, j = i+1, j+1
		default:
			return "", false
		}
	}
	for ; line < len(baseLines); line++ {
		b.WriteString(baseLines[line])
	}
	return b.String(), true
}
