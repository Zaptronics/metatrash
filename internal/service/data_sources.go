package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Data sources (Core 0.112.0, docs/data-sources.md). The
// structured data in a space, found without the agent browsing folders: CSV
// files, folders of filed form copies, and folders of Markdown notes that
// share front matter fields. list_data_sources names them; get_schema
// describes one source's fields. Each source has a logical name, a SQL-style
// name made from its path, for execute_sql in a later slice; the dashboard
// query tool reads the same sources by path. Discovery reads the files at
// head, so a moved or renamed file is simply found at its new place.

const (
	maxDataSources       = 500
	dataSourceExamples   = 3
	dataSourceExampleLen = 60
	frontMatterKeysMax   = 50000
)

// Data source kinds.
const (
	dataSourceCSV   = "csv"
	dataSourceForms = "forms"
	dataSourceNotes = "notes"
	// dataSourceFolder is a folder get_schema was asked for by path that is
	// not one of the kinds above.
	dataSourceFolder = "folder"
	// dataSourceTable is a table of the space's database.
	dataSourceTable = "table"
)

// DataSource is one source in a space.
type DataSource struct {
	// Name is the logical name, unique in the space: lower case letters,
	// digits and _, made from the path.
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Path is the CSV file, or the folder ending in /; empty for a table.
	Path string `json:"path"`
	// Database is a table's database (main).
	Database string `json:"database,omitempty"`
	// Table is a table's own name in its database; Name is the same for
	// main's tables and <database>.<table> for the others'.
	Table string `json:"table,omitempty"`
	// CreatedBy (person or agent) and Locked describe a table: a locked
	// table's columns can't be changed, nor the table dropped, by agents.
	CreatedBy string `json:"createdBy,omitempty"`
	// Locked is set on every table, true or false (0.114.0), so an agent
	// never reads a missing field as unlocked or locked.
	Locked      *bool  `json:"locked,omitempty"`
	Description string `json:"description,omitempty"`
	// Forms are the forms whose filed copies a forms folder holds.
	Forms []string `json:"forms,omitempty"`
	// Capabilities are what may be done with the source: query (dashboard
	// cards and the query tool), sql (read with execute_sql, when the server
	// has it turned on) and write (a table's rows, with execute_sql).
	Capabilities []string `json:"capabilities"`
}

// DataSourcesResult answers list_data_sources.
type DataSourcesResult struct {
	Space     string       `json:"space"`
	State     string       `json:"state"`
	Sources   []DataSource `json:"sources"`
	Truncated bool         `json:"truncated,omitempty"`
}

// DataField is one field of a source.
type DataField struct {
	Name string `json:"name"`
	// Type is guessed from the values: number, date, time, boolean, list
	// or text.
	Type string `json:"type"`
	// Filled is how many rows have a value.
	Filled   int      `json:"filled"`
	Examples []string `json:"examples,omitempty"`
}

// DataSchemaResult answers get_schema.
type DataSchemaResult struct {
	Space  string      `json:"space"`
	State  string      `json:"state"`
	Source DataSource  `json:"source"`
	Rows   int         `json:"rows"`
	Fields []DataField `json:"fields"`
}

// genericFrontMatterKeys are keys ordinary pages carry; sharing only these
// doesn't make a folder of notes a data source.
var genericFrontMatterKeys = map[string]bool{"title": true, "description": true, "tags": true, "summary": true, "author": true,
	"date": true, "layout": true, "order": true, "weight": true, "aliases": true, "draft": true, "slug": true, "lang": true}

// frontMatterInfo is what discovery needs from one Markdown file.
type frontMatterInfo struct {
	keys  []string
	form  string
	filed bool
}

// frontMatterKeysCache keeps each blob's front matter keys, so discovery
// after a change reads only the new blobs.
type frontMatterKeysCache struct {
	mu      sync.Mutex
	entries map[string]frontMatterInfo
}

func (c *frontMatterKeysCache) get(blob string) (frontMatterInfo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	info, ok := c.entries[blob]
	return info, ok
}

func (c *frontMatterKeysCache) put(blob string, info frontMatterInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= frontMatterKeysMax {
		c.entries = map[string]frontMatterInfo{}
	}
	c.entries[blob] = info
}

// dataCatalogCache keeps a space's catalog by its files, so repeated calls
// at the same head cost nothing.
type dataCatalogCache struct {
	mu      sync.Mutex
	entries map[string][]DataSource
	order   []string
}

func (c *dataCatalogCache) get(key string) ([]DataSource, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[key]
	return v, ok
}

func (c *dataCatalogCache) put(key string, v []DataSource) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string][]DataSource{}
	}
	if _, ok := c.entries[key]; !ok {
		c.order = append(c.order, key)
	}
	c.entries[key] = v
	for len(c.order) > queryCacheEntries {
		delete(c.entries, c.order[0])
		c.order = c.order[1:]
	}
}

var sqlNameRun = regexp.MustCompile(`[^a-z0-9]+`)

// dataSourceName is the logical name for a source path: the path without
// .csv or the trailing /, lower case, other characters as _.
func dataSourceName(p string) string {
	p = strings.TrimSuffix(p, "/")
	if strings.HasSuffix(strings.ToLower(p), ".csv") {
		p = p[:len(p)-4]
	}
	name := strings.Trim(sqlNameRun.ReplaceAllString(strings.ToLower(p), "_"), "_")
	if name == "" {
		name = "space"
	}
	if name[0] >= '0' && name[0] <= '9' {
		name = "t_" + name
	}
	if len(name) > 60 {
		name = strings.TrimRight(name[:60], "_")
	}
	return name
}

// dataSourceRowFile reports whether p, a file of a folder, is one of the
// folder's rows as a folder source reads them.
func dataSourceRowFile(p string, f record) bool {
	name := path.Base(p)
	return f.Virtual == nil && f.Record == nil && strings.HasSuffix(strings.ToLower(name), ".md") && !isAgentsFile(p) && !strings.HasPrefix(name, ".")
}

// dataCatalog finds every data source in the space at head, sorted by path.
func (s *Service) dataCatalog(ctx context.Context, r *repository, files map[string]record) ([]DataSource, error) {
	var csvs []string
	folders := map[string][]string{}
	for p, f := range files {
		if hasDotName(p) || isFolderFile(p) || f.Record != nil {
			continue
		}
		if strings.HasSuffix(strings.ToLower(p), ".csv") {
			if f.Virtual != nil && f.Virtual.TextSHA256 == "" {
				continue
			}
			csvs = append(csvs, p)
			continue
		}
		if dataSourceRowFile(p, f) {
			dir := path.Dir(p)
			if dir == "." {
				dir = ""
			} else {
				dir += "/"
			}
			folders[dir] = append(folders[dir], p)
		}
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00", r.path)
	sort.Strings(csvs)
	for _, p := range csvs {
		fmt.Fprintf(h, "c%s\x00", p)
	}
	dirs := make([]string, 0, len(folders))
	for dir, paths := range folders {
		dirs = append(dirs, dir)
		sort.Strings(paths)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		for _, p := range folders[dir] {
			fmt.Fprintf(h, "m%s\x00%s\x00", p, files[p].Blob)
		}
	}
	key := hex.EncodeToString(h.Sum(nil))
	if v, ok := s.dataCatalogCache.get(key); ok {
		return v, nil
	}

	// Front matter of the Markdown files not seen before.
	var need []string
	for _, dir := range dirs {
		if len(folders[dir]) > maxQuerySourceRows {
			continue
		}
		for _, p := range folders[dir] {
			if _, ok := s.frontMatterKeys.get(files[p].Blob); !ok {
				need = append(need, files[p].Blob)
			}
		}
	}
	for len(need) > 0 {
		batch := need
		if len(batch) > 500 {
			batch = need[:500]
		}
		need = need[len(batch):]
		texts, err := r.blobs(ctx, batch)
		if err != nil {
			return nil, err
		}
		for _, blob := range batch {
			values := markdownRowValues(string(texts[blob]))
			keys, _ := splitFrontMatter(string(texts[blob]))
			info := frontMatterInfo{}
			for k := range values {
				info.keys = append(info.keys, k)
			}
			sort.Strings(info.keys)
			_, submitted := keys["submittedAt"]
			if form := unquoteFrontMatter(strings.TrimSpace(keys["form"])); form != "" && submitted {
				info.filed, info.form = true, form
			}
			s.frontMatterKeys.put(blob, info)
		}
	}

	var sources []DataSource
	for _, p := range csvs {
		sources = append(sources, DataSource{Kind: dataSourceCSV, Path: p})
	}
	for _, dir := range dirs {
		paths := folders[dir]
		if len(paths) > maxQuerySourceRows {
			continue
		}
		forms := map[string]bool{}
		var shared map[string]bool
		notes := len(paths) >= 2
		for _, p := range paths {
			info, _ := s.frontMatterKeys.get(files[p].Blob)
			if info.filed {
				forms[info.form] = true
				continue
			}
			base := strings.ToLower(path.Base(p))
			if base == "readme.md" || base == "index.md" || base == "dashboard.md" {
				continue
			}
			if len(info.keys) == 0 {
				notes = false
				continue
			}
			if shared == nil {
				shared = map[string]bool{}
				for _, k := range info.keys {
					if !genericFrontMatterKeys[k] {
						shared[k] = true
					}
				}
				continue
			}
			got := map[string]bool{}
			for _, k := range info.keys {
				got[k] = true
			}
			for k := range shared {
				if !got[k] {
					delete(shared, k)
				}
			}
		}
		switch {
		case len(forms) > 0:
			src := DataSource{Kind: dataSourceForms, Path: dir}
			for f := range forms {
				src.Forms = append(src.Forms, f)
			}
			sort.Strings(src.Forms)
			if len(src.Forms) == 1 {
				src.Description = "Filed copies of the form " + src.Forms[0] + ", one row each."
			} else {
				src.Description = "Filed copies of the forms " + strings.Join(src.Forms, ", ") + ", one row each."
			}
			sources = append(sources, src)
		case notes && len(shared) > 0:
			sources = append(sources, DataSource{Kind: dataSourceNotes, Path: dir, Description: "Markdown notes, one row each; front matter keys are the fields."})
		}
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Path < sources[j].Path })
	taken := map[string]int{}
	for i := range sources {
		name := dataSourceName(sources[i].Path)
		taken[name]++
		if n := taken[name]; n > 1 {
			name = fmt.Sprintf("%s_%d", name, n)
		}
		sources[i].Name = name
		sources[i].Capabilities = []string{"query"}
		if s.sql != nil {
			sources[i].Capabilities = append(sources[i].Capabilities, "sql")
		}
		if sources[i].Kind == dataSourceCSV && sources[i].Description == "" {
			sources[i].Description = "A CSV file; its first line names the fields."
		}
	}
	s.dataCatalogCache.put(key, sources)
	return sources, nil
}

// cleanScope checks a folder scope (a pinned folder or a prefix): "" or a
// folder ending in /.
func cleanScope(scope string) (string, error) {
	if scope == "" {
		return "", nil
	}
	scope = strings.TrimPrefix(scope, "/")
	if !strings.HasSuffix(scope, "/") || !validPath(strings.TrimSuffix(scope, "/")) {
		return "", invalid("prefix must be a folder ending in /.")
	}
	return scope, nil
}

// listDataSources lists the sources under scope (a folder ending in /, or
// "" for the space).
func (s *Service) listDataSources(ctx context.Context, r *repository, space, scope string) (DataSourcesResult, error) {
	scope, err := cleanScope(scope)
	if err != nil {
		return DataSourcesResult{}, err
	}
	state, files, err := r.snapshot(ctx, "")
	if err != nil {
		return DataSourcesResult{}, err
	}
	all, err := s.spaceCatalog(ctx, r, files, scope)
	if err != nil {
		return DataSourcesResult{}, err
	}
	result := DataSourcesResult{Space: space, State: state, Sources: []DataSource{}}
	for _, src := range all {
		if !strings.HasPrefix(src.Path, scope) || src.Kind == dataSourceTable && scope != "" {
			continue
		}
		if len(result.Sources) == maxDataSources {
			result.Truncated = true
			break
		}
		result.Sources = append(result.Sources, src)
	}
	return result, nil
}

// dataSchema describes one source under scope: source is a name from
// list_data_sources, or a path (from scope) of a .csv file or a folder
// ending in /.
func (s *Service) dataSchema(ctx context.Context, r *repository, space, scope, source string) (DataSchemaResult, error) {
	scope, err := cleanScope(scope)
	if err != nil {
		return DataSchemaResult{}, err
	}
	source = strings.TrimSpace(source)
	if source == "" || len(source) > 241 {
		return DataSchemaResult{}, invalid("source is a name from list_data_sources, or a .csv file or a folder ending in /.")
	}
	state, files, err := r.snapshot(ctx, "")
	if err != nil {
		return DataSchemaResult{}, err
	}
	all, err := s.spaceCatalog(ctx, r, files, scope)
	if err != nil {
		return DataSchemaResult{}, err
	}
	var found *DataSource
	byPath := strings.Contains(source, "/") || strings.HasSuffix(strings.ToLower(source), ".csv")
	if !byPath {
		for i := range all {
			if (all[i].Name == source || all[i].Kind == dataSourceTable && strings.EqualFold(all[i].Name, source)) && strings.HasPrefix(all[i].Path, scope) {
				found = &all[i]
				break
			}
		}
		if found == nil {
			return DataSchemaResult{}, problem(404, "not_found", "No data source is named "+source+"; list_data_sources names them.")
		}
	} else {
		p := strings.TrimPrefix(source, "/")
		folder := strings.HasSuffix(p, "/")
		p = strings.Trim(path.Clean("/"+scope+p), "/")
		if folder && p != "" {
			p += "/"
		}
		if p == "" && !folder || p != "" && !validPath(strings.TrimSuffix(p, "/")) {
			return DataSchemaResult{}, invalid("source is not a valid path in this space.")
		}
		if !strings.HasPrefix(p, scope) || hasDotName(strings.TrimSuffix(p, "/")) {
			return DataSchemaResult{}, missing()
		}
		if !folder && !strings.HasSuffix(strings.ToLower(p), ".csv") {
			return DataSchemaResult{}, invalid("source must be a .csv file or a folder ending in /.")
		}
		for i := range all {
			if all[i].Path == p {
				found = &all[i]
				break
			}
		}
		if found == nil {
			kind := dataSourceFolder
			if !folder {
				kind = dataSourceCSV
			}
			// Not listed, so execute_sql can't name it.
			found = &DataSource{Name: dataSourceName(p), Kind: kind, Path: p, Capabilities: []string{"query"}}
		}
	}
	if found.Kind == dataSourceTable {
		fields, rows, err := s.tableSchema(ctx, r, DatabaseTable{Name: found.Table, Database: found.Database})
		if err != nil {
			return DataSchemaResult{}, err
		}
		return DataSchemaResult{Space: space, State: state, Source: *found, Rows: rows, Fields: fields}, nil
	}
	sourceKind := querySourceFolder
	if found.Kind == dataSourceCSV {
		sourceKind = querySourceCSV
	}
	src, err := s.loadQuerySource(ctx, r, files, found.Path, sourceKind)
	if err != nil {
		return DataSchemaResult{}, err
	}
	result := DataSchemaResult{Space: space, State: state, Source: *found, Rows: len(src.rows), Fields: []DataField{}}
	for _, name := range src.fields {
		result.Fields = append(result.Fields, describeField(name, src.rows))
	}
	return result, nil
}

var (
	dateValuePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}([T ]\d{2}:\d{2}(:\d{2})?(\.\d+)?(Z|[+-]\d{2}:?\d{2})?)?$`)
	timeValuePattern = regexp.MustCompile(`^\d{1,2}:\d{2}(:\d{2})?$`)
)

// describeField guesses a field's type from its values and gives a few
// examples. file and folder name places, not values, so give none.
func describeField(name string, rows []queryRow) DataField {
	field := DataField{Name: name}
	number, date, clock, boolean, list := true, true, true, true, false
	seen := map[string]bool{}
	for _, row := range rows {
		values := row.values[name]
		if len(values) > 1 {
			list = true
		}
		filled := false
		for _, v := range values {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			filled = true
			if _, ok := queryNumber(v); !ok {
				number = false
			}
			if !dateValuePattern.MatchString(v) {
				date = false
			}
			if !timeValuePattern.MatchString(v) {
				clock = false
			}
			switch strings.ToLower(v) {
			case "true", "false", "yes", "no":
			default:
				boolean = false
			}
			if name != "file" && name != "folder" && len(field.Examples) < dataSourceExamples && !seen[v] {
				seen[v] = true
				if r := []rune(v); len(r) > dataSourceExampleLen {
					v = strings.TrimSpace(string(r[:dataSourceExampleLen])) + "…"
				}
				field.Examples = append(field.Examples, v)
			}
		}
		if filled {
			field.Filled++
		}
	}
	switch {
	case field.Filled == 0:
		field.Type = "text"
	case list:
		field.Type = "list"
	case date:
		field.Type = "date"
	case clock:
		field.Type = "time"
	case number:
		field.Type = "number"
	case boolean:
		field.Type = "boolean"
	default:
		field.Type = "text"
	}
	return field
}

// spaceCatalog is the file sources and, for the whole space (scope ""),
// the tables of its database. A table keeps its own name; a file source
// with the same name gets _file after it.
func (s *Service) spaceCatalog(ctx context.Context, r *repository, files map[string]record, scope string) ([]DataSource, error) {
	all, err := s.dataCatalog(ctx, r, files)
	if err != nil {
		return nil, err
	}
	if scope != "" {
		return all, nil
	}
	tables, err := s.databaseTables(ctx, r)
	if err != nil {
		return nil, err
	}
	if len(tables) == 0 {
		return all, nil
	}
	taken := map[string]bool{}
	out := make([]DataSource, 0, len(all)+len(tables))
	for _, t := range tables {
		caps := []string{"write"}
		if s.sql != nil {
			caps = []string{"sql", "write"}
		}
		name, desc := t.Name, "A table of the space's database."
		if t.Database != spaceDatabaseName {
			name, desc = t.Database+"."+t.Name, "A table of the space's "+t.Database+" database."
		} else {
			taken[strings.ToLower(t.Name)] = true
		}
		out = append(out, DataSource{Name: name, Kind: dataSourceTable, Database: t.Database, Table: t.Name, CreatedBy: t.CreatedBy, Locked: &t.Locked,
			Description: desc, Capabilities: caps})
	}
	for _, src := range all {
		if taken[strings.ToLower(src.Name)] {
			src.Name += "_file"
		}
		out = append(out, src)
	}
	return out, nil
}
