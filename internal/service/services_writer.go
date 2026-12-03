package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
)

// checkServicesWriter refuses a write to path that adds or changes a GitHub
// service unless the writer is the space owner, or someone who acts for the
// owner account (an organisation's admin, extension.Hooks.ActsFor). A GitHub
// folder pulls and pushes through the space owner's GitHub installation, which
// may reach every repository of their organisation, so naming the repository
// (or its branch, or turning push on) is the owner's decision, like actions
// that spend the owner's tokens (checkActionsWriter). Without this, any writer
// of the space could point a folder at another of the owner's repositories and
// pull its source in, or push into it (security audit 2026-12-03, F-02).
//
// Removing a GitHub service takes access away, so any writer the locks allow
// may still do that; other kinds of service are unaffected. Writes with no
// signed-in writer (the server's own console and migrations: owned spaces take
// no space keys) are not limited here. A folder action's job acts for the
// person who pays for it, so it may change GitHub services only when that is
// the owner and a contributor isn't paying.
func (s *Service) checkServicesWriter(ctx context.Context, r *repository, files map[string]record, path, text string) error {
	if !r.owned {
		return nil // GitHub folders work only in account-owned spaces
	}
	old, err := r.configText(ctx, files, configFolder(path))
	if err != nil {
		return err
	}
	before, after := githubServiceKeys(old), githubServiceKeys(text)
	added := false
	for k := range after {
		if !before[k] {
			added = true
			break
		}
	}
	if !added {
		return nil
	}
	actor := ""
	if job := runnerJobOf(ctx); job != nil {
		if job.contributor {
			return problem(403, "forbidden", path+": this job is paid for by a contributor who opted in, so it cannot add or change GitHub services.")
		}
		actor = job.payerID
	} else if identity, _ := ctx.Value(mcpIdentityKey{}).(mcpIdentity); identity.oauth != nil {
		actor = identity.oauth.UserID
	} else if identity.key != "" {
		actor = "space key"
	} else {
		return nil
	}
	owner := s.repositoryOwner(r)
	if owner != "" && (actor == owner || (s.ownedDB != nil && s.ownedDB.actsFor(ctx, actor, owner))) {
		return nil
	}
	return problem(403, "forbidden", path+": only the space owner can connect a folder to a GitHub repository or change its repository, branch or push setting, because the folder pulls and pushes through the owner's GitHub connection. Ask the owner to set it up; you can still remove a GitHub service.")
}

// githubServiceKeys reads the GitHub services of a configuration text as
// comparable keys: everything that decides which repository is reached and
// how (repository names compare without case, as GitHub's do).
func githubServiceKeys(text string) map[string]bool {
	var cfg struct {
		Services []json.RawMessage `json:"services"`
	}
	keys := map[string]bool{}
	if json.Unmarshal([]byte(text), &cfg) != nil {
		return keys
	}
	for _, raw := range cfg.Services {
		var fields map[string]any
		if json.Unmarshal(raw, &fields) != nil || fields["type"] != "github" {
			continue
		}
		if repo, ok := fields["repo"].(string); ok {
			fields["repo"] = strings.ToLower(repo)
		}
		names := make([]string, 0, len(fields))
		for name := range fields {
			names = append(names, name)
		}
		sort.Strings(names)
		var b strings.Builder
		for _, name := range names {
			v, _ := json.Marshal(fields[name])
			b.WriteString(name + "=" + string(v) + ";")
		}
		keys[b.String()] = true
	}
	return keys
}
