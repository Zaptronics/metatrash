package service

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// File times (0.138.0, Obsidian release G): when each file and folder
// directly in a folder last changed, so Slate Viewer can sort its Files list
// newest first as a personal choice. Read from the space's history: the
// newest commit that touched each path, looking back at most maxTimesCommits
// commits; paths not found that far back get no time (the list then puts
// them last), and truncated says so.

const maxTimesCommits = 3000

// TimesResult is GET .../times?folder=.
type TimesResult struct {
	Space  string `json:"space"`
	State  string `json:"state"`
	Folder string `json:"folder"`
	// Times by path (files, and folders as "name/"), RFC 3339.
	Times     map[string]string `json:"times"`
	Truncated bool              `json:"truncated,omitempty"`
}

func (s *Service) fileTimes(ctx context.Context, r *repository, space, folder string) (TimesResult, error) {
	if folder != "" && (!strings.HasSuffix(folder, "/") || !validPath(strings.TrimSuffix(folder, "/"))) {
		return TimesResult{}, invalid(`folder is "" for the top of the space, or a folder path ending in /.`)
	}
	head, files, err := r.snapshot(ctx, "")
	if err != nil {
		return TimesResult{}, err
	}
	result := TimesResult{Space: space, State: head, Folder: folder, Times: map[string]string{}}
	if head == "" {
		return result, nil
	}
	// What is directly in the folder now: its files, and its folders as "name/".
	want := map[string]bool{}
	for p := range files {
		if !strings.HasPrefix(p, folder) {
			continue
		}
		rest := p[len(folder):]
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			want[folder+rest[:i+1]] = true
		} else if rest != "" {
			want[p] = true
		}
	}
	if len(want) == 0 {
		return result, nil
	}
	args := []string{"log", "--first-parent", "--no-renames", "--name-only", "--format=%x1e%ct", "--max-count=" + strconv.Itoa(maxTimesCommits), head, "--"}
	if folder != "" {
		args = append(args, ":(literal)"+strings.TrimSuffix(folder, "/"))
	}
	b, err := git(ctx, r.path, "", nil, args...)
	if err != nil {
		return TimesResult{}, err
	}
	commits := 0
	for _, entry := range strings.Split(string(b), "\x1e") {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		commits++
		stamp, names, _ := strings.Cut(entry, "\n")
		secs, err := strconv.ParseInt(strings.TrimSpace(stamp), 10, 64)
		if err != nil {
			continue
		}
		when := time.Unix(secs, 0).UTC().Format(time.RFC3339)
		for _, name := range strings.Split(names, "\n") {
			name = strings.TrimSpace(name)
			if name == "" || !strings.HasPrefix(name, folder) {
				continue
			}
			key := name
			if rest := name[len(folder):]; strings.Contains(rest, "/") {
				key = folder + rest[:strings.IndexByte(rest, '/')+1]
			}
			if want[key] {
				if _, done := result.Times[key]; !done {
					result.Times[key] = when
				}
			}
		}
		if len(result.Times) == len(want) {
			return result, nil
		}
	}
	result.Truncated = commits >= maxTimesCommits && len(result.Times) < len(want)
	return result, nil
}

// serveTimes handles GET .../times?folder=.
func (h *httpAdapter) serveTimes(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	for k, values := range q {
		if k != "folder" || len(values) != 1 {
			err = errBadBody
		}
	}
	if err != nil {
		sendError(w, invalid("Send folder (ending in /, or empty for the top of the space) once."))
		return
	}
	out, err := h.service.fileTimes(r.Context(), repo, space, q.Get("folder"))
	if err != nil {
		sendError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	sendJSON(w, 200, out)
}

// changeTimes is each path's newest and oldest change ([modified, created],
// RFC 3339) in the newest maxTimesCommits commits of head's first-parent
// history (0.144.0, file.mtime and file.ctime in a base). A path not seen
// there is left out; one seen only once has the same two times.
func (r *repository) changeTimes(ctx context.Context, head string, paths []string) (map[string][2]string, error) {
	out := map[string][2]string{}
	if head == "" || len(paths) == 0 {
		return out, nil
	}
	want := make(map[string]bool, len(paths))
	for _, p := range paths {
		want[p] = true
	}
	b, err := git(ctx, r.path, "", nil, "log", "--first-parent", "--no-renames", "--name-only", "--format=%x1e%ct", "--max-count="+strconv.Itoa(maxTimesCommits), head, "--")
	if err != nil {
		return nil, err
	}
	for _, entry := range strings.Split(string(b), "\x1e") {
		stamp, names, _ := strings.Cut(entry, "\n")
		secs, err := strconv.ParseInt(strings.TrimSpace(stamp), 10, 64)
		if err != nil {
			continue
		}
		when := time.Unix(secs, 0).UTC().Format(time.RFC3339)
		for _, name := range strings.Split(names, "\n") {
			name = strings.TrimSpace(name)
			if !want[name] {
				continue
			}
			// Newest first: the first time seen is the last change, each later one an older one.
			t, seen := out[name]
			if !seen {
				t[0] = when
			}
			t[1] = when
			out[name] = t
		}
	}
	return out, nil
}
