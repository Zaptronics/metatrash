package service

import (
	"bytes"
	"context"
	"encoding/json"
	"sort"
	"strings"
)

// Paths in folder settings follow a move (0.109.0). When a file or folder
// moves, every .metatrash.json of the space that names a moved path is
// updated in the same commit, so a folder's templates, default template,
// home page, children and readOnly names keep pointing at the same files.
// A folder that moves keeps its own relative paths right too: one naming a
// file that stayed behind is rewritten to reach it from the new place.
//
// Only these keys are paths to other files. An entry is left as it is when
// it is a pattern (readOnly *.pdf), when the file left its folder (home,
// readOnly and children name things in the folder itself), when the writer
// may not change that key (locks), and inside GitHub folders, whose
// settings files mirror the repository.

// pathMoves is one move: a file (from → to) or a folder (from/ → to/).
type pathMoves struct {
	from, to string
	folder   bool
}

// dest is where p (a file, or a folder without its slash) is after the move.
func (m pathMoves) dest(p string) (string, bool) {
	if !m.folder {
		return m.to, p == m.from
	}
	from, to := strings.TrimSuffix(m.from, "/")+"/", strings.TrimSuffix(m.to, "/")+"/"
	if p+"/" == from {
		return strings.TrimSuffix(to, "/"), true
	}
	if rest, ok := strings.CutPrefix(p, from); ok {
		return to + rest, true
	}
	return p, false
}

// folderDest is where folder (""/"a/b/") is after the move.
func (m pathMoves) folderDest(folder string) string {
	if folder == "" || !m.folder {
		return folder
	}
	p, moved := m.dest(strings.TrimSuffix(folder, "/"))
	if !moved {
		return folder
	}
	return p + "/"
}

// relativePath writes target (a space path) from folder ("" or "a/b/"),
// climbing with ../ where it must.
func relativePath(folder, target string) string {
	from := strings.Split(strings.Trim(folder, "/"), "/")
	if folder == "" {
		from = nil
	}
	to := strings.Split(target, "/")
	common := 0
	for common < len(from) && common < len(to)-1 && from[common] == to[common] {
		common++
	}
	return strings.Repeat("../", len(from)-common) + strings.Join(to[common:], "/")
}

// movedTemplateEntry is a templates entry (or defaultTemplate) of a folder
// that was oldFolder and is newFolder, after the move.
func movedTemplateEntry(entry, oldFolder, newFolder string, m pathMoves) (string, bool) {
	if entry == "" {
		return entry, false
	}
	target := resolveTemplate(oldFolder, entry)
	if target == "" {
		return entry, false
	}
	newTarget, moved := m.dest(target)
	if !moved && (oldFolder == newFolder || strings.HasPrefix(entry, "/")) {
		return entry, false
	}
	out := "/" + newTarget
	if !strings.HasPrefix(entry, "/") {
		out = relativePath(newFolder, newTarget)
	}
	return out, out != entry
}

// movedName is a name in a folder (home, children, readOnly) after the
// move: renamed only when the thing stays in the same folder.
func movedName(name, oldFolder, newFolder string, m pathMoves) (string, bool) {
	slash := strings.HasSuffix(name, "/")
	bare := strings.TrimSuffix(name, "/")
	if bare == "" || strings.ContainsAny(bare, "*?[\\/") {
		return name, false
	}
	newPath, moved := m.dest(oldFolder + bare)
	if !moved || fileFolder(newPath) != newFolder {
		return name, false
	}
	out := newPath[len(newFolder):]
	if slash {
		out += "/"
	}
	return out, out != name
}

// rewriteConfigPaths is the settings text of a folder that was oldFolder and
// is newFolder with its paths moved; changed is false when none moved, and
// keys lists what changed.
func rewriteConfigPaths(text, oldFolder, newFolder string, m pathMoves) (out string, keys []string) {
	c, err := parseFolderConfig(text)
	if err != nil {
		return text, nil
	}
	order, values, err := orderedConfig(text)
	if err != nil {
		return text, nil
	}
	set := func(key string, v any) {
		b, _ := json.Marshal(v)
		values[key] = b
		keys = append(keys, key)
	}
	if len(c.Templates) > 0 {
		next, changed := make([]string, len(c.Templates)), false
		for i, entry := range c.Templates {
			var ch bool
			next[i], ch = movedTemplateEntry(entry, oldFolder, newFolder, m)
			changed = changed || ch
		}
		if changed {
			set("templates", next)
		}
	}
	if c.DefaultTemplate != nil {
		if next, ok := movedTemplateEntry(*c.DefaultTemplate, oldFolder, newFolder, m); ok {
			set("defaultTemplate", next)
		}
	}
	if c.Home != nil {
		if next, ok := movedName(*c.Home, oldFolder, newFolder, m); ok {
			set("home", next)
		}
	}
	if len(c.Children) > 0 {
		next, changed := map[string]string{}, false
		for name, about := range c.Children {
			renamed, ok := movedName(strings.TrimSuffix(name, "/")+"/", oldFolder, newFolder, m)
			if ok {
				renamed = strings.TrimSuffix(renamed, "/")
				if strings.HasSuffix(name, "/") {
					renamed += "/"
				}
				changed = true
			} else {
				renamed = name
			}
			next[renamed] = about
		}
		if changed {
			set("children", next)
		}
	}
	if len(c.ReadOnly) > 0 {
		next, changed := lockMap{}, false
		for name, level := range c.ReadOnly {
			renamed, ok := movedName(name, oldFolder, newFolder, m)
			changed = changed || ok
			next[renamed] = level
		}
		if changed {
			set("readOnly", map[string]string(next))
		}
	}
	if len(keys) == 0 {
		return text, nil
	}
	var b bytes.Buffer
	b.WriteString("{")
	for i, k := range order {
		if i > 0 {
			b.WriteString(",")
		}
		name, _ := json.Marshal(k)
		b.Write(name)
		b.WriteString(":")
		b.Write(values[k])
	}
	b.WriteString("}")
	var indented bytes.Buffer
	if err := json.Indent(&indented, b.Bytes(), "", "  "); err != nil {
		return text, nil
	}
	indented.WriteString("\n")
	if _, err := parseFolderConfig(indented.String()); err != nil {
		return text, nil
	}
	sort.Strings(keys)
	return indented.String(), keys
}

// moveSettingsPaths adds, to a move about to be committed, the settings
// files whose paths it moves. after is the space after the move (configs
// at their new places, blobs unchanged); texts and the returned changes go
// to the same commit.
func (r *repository) moveSettingsPaths(ctx context.Context, after map[string]record, m pathMoves, texts map[string]string, github map[string]bool) ([]commitChange, error) {
	var configs []string
	for p := range after {
		if isFolderConfig(p) {
			configs = append(configs, p)
		}
	}
	sort.Strings(configs)
	person := writerOf(ctx)
	// Lock checks read settings from Git, so they leave out the folder
	// files this commit adds (not stored yet).
	stored := after
	if len(texts) > 0 {
		stored = make(map[string]record, len(after))
		for p, f := range after {
			if _, pending := texts[p]; !pending {
				stored[p] = f
			}
		}
	}
	var changes []commitChange
	for _, p := range configs {
		if _, written := texts[p]; written {
			continue
		}
		newFolder := fileFolder(p)
		if githubFolderAround(github, newFolder) != "" {
			continue
		}
		oldFolder := newFolder
		if m.folder {
			to := strings.TrimSuffix(m.to, "/") + "/"
			if rest, ok := strings.CutPrefix(newFolder, to); ok {
				oldFolder = strings.TrimSuffix(m.from, "/") + "/" + rest
			}
		}
		f := after[p]
		b, err := r.blob(ctx, f.Blob)
		if err != nil {
			return nil, err
		}
		text, keys := rewriteConfigPaths(string(b), oldFolder, newFolder, m)
		if len(keys) == 0 || int64(len(text)) > r.limits.MaxFileBytes {
			continue
		}
		// The writer's locks apply as to any settings write: a key it may
		// not change keeps its old path.
		if r.checkLocks(ctx, stored, p, text, person) != nil {
			continue
		}
		f.Bytes = int64(len(text))
		after[p] = f
		texts[p] = text
		changes = append(changes, commitChange{f.ID, "write", p})
	}
	return changes, nil
}
