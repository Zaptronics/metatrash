package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// Console tools for virtual files' content (0.109.0): which current virtual
// files have lost their content in the bucket (a read-only check), who owns
// the bucket, and what the sweep would delete. They run beside the service
// with its accounts config and data directory, and read Git without a lock.

// VirtualFiles is the bucket and the owned spaces, opened for the console.
type VirtualFiles struct {
	store   bucketStore
	origin  string
	dataDir string
	spaces  []AdminSpace
}

// VirtualFiles opens agents.downloads from the accounts config and lists the
// owned spaces whose repositories are in dataDir.
func (d *AdminDB) VirtualFiles(ctx context.Context, dataDir string) (*VirtualFiles, error) {
	if d.config.Agents == nil || d.config.Agents.Downloads == nil {
		return nil, fmt.Errorf("this server keeps no virtual files: the accounts config has no agents.downloads")
	}
	store, err := d.config.Agents.Downloads.store()
	if err != nil {
		return nil, err
	}
	spaces, err := d.Spaces(ctx)
	if err != nil {
		return nil, err
	}
	return newVirtualFiles(store, d.config.Origin, dataDir, spaces), nil
}

func newVirtualFiles(store bucketStore, origin, dataDir string, spaces []AdminSpace) *VirtualFiles {
	return &VirtualFiles{store: store, origin: origin, dataDir: dataDir, spaces: spaces}
}

// Origin is this server's origin, as the bucket marker names it.
func (v *VirtualFiles) Origin() string { return v.origin }

// Owner reads the bucket's marker; ok is false when there is none.
func (v *VirtualFiles) Owner(ctx context.Context) (BucketOwner, bool, error) {
	return readBucketOwner(ctx, v.store)
}

// SweepAllowed is nil when this server's sweep may delete from the bucket.
func (v *VirtualFiles) SweepAllowed(ctx context.Context) error {
	return sweepAllowed(ctx, v.store, v.origin)
}

// Claim marks the bucket as this server's.
func (v *VirtualFiles) Claim(ctx context.Context, force bool) (BucketOwner, error) {
	return claimBucket(ctx, v.store, v.origin, time.Now(), force)
}

// MissingVirtualFile is a current virtual file whose content (or text) is
// not in the bucket.
type MissingVirtualFile struct {
	Space   string `json:"space"`
	SpaceID string `json:"spaceId"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Type    string `json:"type"`
	SHA256  string `json:"sha256"`
	// Missing is "content" (the file itself cannot be opened) or "text" (its
	// text or Markdown, which agents read, is gone).
	Missing string `json:"missing"`
	// Uploaded is when the file's current version was committed.
	Uploaded time.Time `json:"uploaded"`
}

// VirtualCheck is what the check looked at.
type VirtualCheck struct {
	Spaces  int                  `json:"spaces"`
	Files   int                  `json:"files"`
	Missing []MissingVirtualFile `json:"missing"`
	// Errors are spaces that could not be checked.
	Errors []string `json:"errors,omitempty"`
}

func (v *VirtualFiles) repo(s AdminSpace) (*repository, bool) {
	path, err := SpaceRepositoryPath(v.dataDir, true, s.ID)
	if err != nil {
		return nil, false
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return nil, false
	}
	return &repository{path: path, id: s.ID, owned: true}, true
}

func (v *VirtualFiles) selected(only string) ([]AdminSpace, error) {
	if only == "" {
		return v.spaces, nil
	}
	ref := strings.ToLower(strings.Trim(strings.TrimSpace(only), "/"))
	for _, s := range v.spaces {
		if s.ID == ref || strings.ToLower(s.Owner+"/"+s.Slug) == ref {
			return []AdminSpace{s}, nil
		}
	}
	return nil, ErrNoSpace
}

// Missing lists every current virtual file, in every owned space (or the one
// named by only), whose content is not in the bucket. It changes nothing.
func (v *VirtualFiles) Missing(ctx context.Context, only string) (VirtualCheck, error) {
	var out VirtualCheck
	out.Missing = []MissingVirtualFile{}
	spaces, err := v.selected(only)
	if err != nil {
		return out, err
	}
	for _, s := range spaces {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		r, ok := v.repo(s)
		if !ok {
			continue
		}
		name := s.Owner + "/" + s.Slug
		missing, files, err := r.missingVirtual(ctx, v.store)
		if err != nil {
			out.Errors = append(out.Errors, name+": "+err.Error())
			continue
		}
		out.Spaces++
		out.Files += files
		for _, m := range missing {
			m.Space, m.SpaceID = name, s.ID
			out.Missing = append(out.Missing, m)
		}
	}
	return out, nil
}

// currentIndex reads the index at the head; an empty repository has none.
func (r *repository) currentIndex(ctx context.Context) (map[string]storedRecord, error) {
	b, err := git(ctx, r.path, "", nil, "show", "HEAD:"+indexPath)
	if err != nil {
		if _, headErr := git(ctx, r.path, "", nil, "rev-parse", "--verify", "-q", "HEAD"); headErr != nil {
			return map[string]storedRecord{}, nil
		}
		return nil, fmt.Errorf("index unreadable")
	}
	var index map[string]storedRecord
	if err := json.Unmarshal(b, &index); err != nil {
		return nil, fmt.Errorf("index unreadable")
	}
	return index, nil
}

// missingVirtual compares the space's current virtual files with one listing
// of its objects.
func (r *repository) missingVirtual(ctx context.Context, store objectSweeper) ([]MissingVirtualFile, int, error) {
	index, err := r.currentIndex(ctx)
	if err != nil {
		return nil, 0, err
	}
	var virtual []storedRecord
	for _, f := range index {
		if f.Virtual != nil {
			virtual = append(virtual, f)
		}
	}
	if len(virtual) == 0 {
		return nil, 0, nil
	}
	prefix := "files/" + r.id + "/"
	objects, err := store.list(ctx, prefix)
	if err != nil {
		return nil, 0, err
	}
	have := map[string]bool{}
	for _, o := range objects {
		have[strings.TrimPrefix(o.Key, prefix)] = true
	}
	var out []MissingVirtualFile
	for _, f := range virtual {
		v := f.Virtual
		what := ""
		switch {
		case !have[v.SHA256]:
			what = "content"
		case v.TextSHA256 != "" && !have[v.TextSHA256]:
			what = "text"
		default:
			continue
		}
		m := MissingVirtualFile{Path: f.Path, Size: v.Size, Type: v.Type, SHA256: v.SHA256, Missing: what}
		if b, err := git(ctx, r.path, "", nil, "log", "-1", "--format=%cI", "HEAD", "--", f.Path); err == nil {
			m.Uploaded, _ = time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, len(virtual), nil
}

// SweepPlanSpace is what the sweep would remove from one space.
type SweepPlanSpace struct {
	Space   string   `json:"space"`
	SpaceID string   `json:"spaceId"`
	Objects int      `json:"objects"`
	Remove  int      `json:"remove"`
	Bytes   int64    `json:"bytes"`
	Keys    []string `json:"keys"`
}

// SweepPlan runs the sweep without deleting: every owned space's objects
// that no commit names and that are older than a day. Allowed says whether
// the server's own sweep would delete them at all (the bucket owner).
func (v *VirtualFiles) SweepPlan(ctx context.Context, only string) (plan []SweepPlanSpace, allowed error, err error) {
	spaces, err := v.selected(only)
	if err != nil {
		return nil, nil, err
	}
	allowed = v.SweepAllowed(ctx)
	now := time.Now()
	for _, s := range spaces {
		if ctx.Err() != nil {
			return plan, allowed, ctx.Err()
		}
		r, ok := v.repo(s)
		if !ok {
			continue
		}
		dry := &dryRunSweeper{objectSweeper: v.store}
		result, err := sweepSpace(ctx, r, dry, now)
		if err != nil {
			return plan, allowed, fmt.Errorf("%s/%s: %v", s.Owner, s.Slug, err)
		}
		p := SweepPlanSpace{Space: s.Owner + "/" + s.Slug, SpaceID: s.ID, Objects: result.Objects, Keys: []string{}}
		for _, o := range dry.removed {
			p.Remove++
			p.Bytes += o.Size
			p.Keys = append(p.Keys, o.Key)
		}
		if p.Remove > 0 {
			plan = append(plan, p)
		}
	}
	return plan, allowed, nil
}
