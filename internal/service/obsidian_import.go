package service

// Obsidian import (0.131.0, Obsidian release D): POST .../import?folder=
// takes a vault as a zip and adds its files to the space in one commit.
// Files stay where the vault had them, under folder ("" for the top of the
// space). Obsidian's own folders (.obsidian/ and .trash/), other hidden
// files and the litter computers leave in zips (__MACOSX/, .DS_Store,
// Thumbs.db) are left out. Nothing already in the space is replaced: a file
// whose place is taken is skipped and named in the answer, so sending the
// same zip again only adds what is missing. Text files become ordinary
// files; pictures, PDFs and other binaries become virtual files, kept as
// they are (an import never starts a conversion).
//
// A zip may be at most 100 MB, the most a proxy in front of the server lets
// through in one request. Slate Viewer splits a bigger vault into several
// zips of whole files and sends them one after another; each is its own
// commit. GET .../vault-report then checks the folder (vault_report.go).
//
// testdata/obsidian-vault.json holds the skip cases Slate Viewer's zip
// splitter (vaultZip.ts) must agree on.

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	// maxImportZipBytes is the most one import request may send.
	maxImportZipBytes = 100 << 20
	// maxImportBytes bounds what one zip may unpack to, against zip bombs.
	maxImportBytes = 1 << 30
)

// VaultSkipped is a file of the zip left out, and why. Why is one of
// obsidian, trash, hidden, name, exists, clash, locked, size, type, space, stored.
type VaultSkipped struct {
	Path   string `json:"path"`
	Why    string `json:"why"`
	Reason string `json:"reason"`
}

// ImportResult answers an import.
type ImportResult struct {
	Space       string         `json:"space"`
	Folder      string         `json:"folder"`
	OldState    string         `json:"oldState,omitempty"`
	NewState    string         `json:"newState,omitempty"`
	Imported    int            `json:"imported"`
	Notes       int            `json:"notes"`
	Attachments int            `json:"attachments"`
	Skipped     []VaultSkipped `json:"skipped"`
}

// vaultSkip says why a path of a vault is left out: "obsidian" (Obsidian's
// settings), "trash" (Obsidian's deleted files), "junk" (left by the computer
// that made the zip; not reported) or "hidden" (another name starting with a
// dot), else "".
func vaultSkip(p string) string {
	segments := strings.Split(p, "/")
	for i, segment := range segments {
		lower := strings.ToLower(segment)
		switch {
		case lower == ".obsidian":
			return "obsidian"
		case lower == ".trash":
			return "trash"
		case lower == "__macosx":
			return "junk"
		case i == len(segments)-1 && (lower == ".ds_store" || lower == "thumbs.db" || lower == "desktop.ini" || strings.HasPrefix(lower, "._")):
			return "junk"
		case strings.HasPrefix(segment, "."):
			return "hidden"
		}
	}
	return ""
}

var vaultSkipReasons = map[string]string{
	"obsidian": "Obsidian's own settings; Collumii doesn't use them",
	"trash":    "in Obsidian's trash",
	"hidden":   "a hidden file (its name or a folder's starts with a dot)",
}

// vaultEntryName is a zip entry's path, cleaned, or "" when it can't be a
// path (absolute, leaving the zip, or not UTF-8).
func vaultEntryName(raw string) string {
	name := strings.ReplaceAll(raw, "\\", "/")
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	if !utf8.ValidString(name) || strings.HasPrefix(name, "/") || strings.Contains(name, ":") && len(name) > 1 && name[1] == ':' {
		return ""
	}
	for _, segment := range strings.Split(strings.TrimSuffix(name, "/"), "/") {
		if segment == "" || segment == "." || segment == ".." {
			return ""
		}
	}
	return norm.NFC.String(name)
}

// importEntry is one file of the zip to add.
type importEntry struct {
	file *zip.File
	path string // in the space
	text []byte // its text, or nil for a virtual file
	info VirtualInfo
}

// importVault adds the files of zr under folder. The objects of virtual
// files are stored first; the commit runs in the space's write queue.
func (s *Service) importVault(ctx context.Context, r *repository, space, folder string, zr *zip.Reader) (ImportResult, error) {
	result := ImportResult{Space: space, Folder: folder, Skipped: []VaultSkipped{}}
	if folder != "" && (!strings.HasSuffix(folder, "/") || !validPath(strings.TrimSuffix(folder, "/"))) {
		return result, invalid("folder is a folder of this space ending in /, such as Notes/, or \"\" for the top of the space.")
	}
	skip := func(p, why, reason string) {
		result.Skipped = append(result.Skipped, VaultSkipped{Path: p, Why: why, Reason: reason})
	}
	head, files, err := r.snapshot(ctx, "")
	if err != nil {
		return result, err
	}
	github, err := r.githubFolders(ctx, files, nil)
	if err != nil {
		return result, err
	}
	if g := githubFolderAround(github, folder); g != "" {
		return result, problem(409, "conflict", g+" mirrors a GitHub repository, so a vault can't be imported into it; pick another folder.")
	}
	readOnly, err := r.readOnlyRules(ctx, files, nil)
	if err != nil {
		return result, err
	}
	who := writerOf(ctx)
	taken := map[string]string{} // lower-case path -> what holds it
	folders := map[string]bool{} // lower-case folders of the space
	for p := range files {
		taken[strings.ToLower(p)] = p
		for _, f := range folderChain(p) {
			folders[strings.ToLower(strings.TrimSuffix(f, "/"))] = true
		}
	}
	store, _ := s.spaceFiles()
	virtualOK := store != nil && r.owned && r.id != ""
	var entries []importEntry
	var unpacked int64
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") || f.FileInfo().IsDir() {
			continue
		}
		name := vaultEntryName(f.Name)
		if name == "" {
			skip(f.Name, "name", "not a name a file can have here")
			continue
		}
		why := vaultSkip(name)
		if why == "junk" {
			continue
		}
		if why != "" {
			skip(name, why, vaultSkipReasons[why])
			continue
		}
		p := folder + name
		segments := strings.Split(name, "/")
		switch {
		case f.Mode()&(1<<27|1<<26) != 0 || !f.Mode().IsRegular():
			skip(name, "type", "a link or special file, not an ordinary file")
			continue
		case f.Flags&1 != 0:
			skip(name, "type", "encrypted in the zip; unzip it and zip it again without a password")
			continue
		case f.Method != zip.Store && f.Method != zip.Deflate:
			skip(name, "type", "packed in a way this server can't unpack; zip it again with the usual settings")
			continue
		case isFolderConfigName(segments[len(segments)-1]):
			skip(name, "name", "the name of Collumii's folder settings file")
			continue
		case !validPath(p):
			skip(name, "name", "name not allowed here (no control characters or reserved names; at most 8 folders deep and 240 bytes)")
			continue
		case f.UncompressedSize64 > maxVirtualBytes:
			skip(name, "size", fmt.Sprintf("over %d MB, the most one file may be", maxVirtualBytes>>20))
			continue
		}
		lower := strings.ToLower(p)
		if held, ok := taken[lower]; ok {
			if strings.HasPrefix(held, "\x00") {
				skip(name, "name", "the zip holds it twice (names differ only in capitals)")
			} else {
				skip(name, "exists", "already here; nothing was replaced")
			}
			continue
		}
		if folders[lower] {
			skip(name, "clash", "a folder here has this name")
			continue
		}
		clash := false
		for _, f := range folderChain(p) {
			if f == "" {
				continue
			}
			if held, ok := taken[strings.ToLower(strings.TrimSuffix(f, "/"))]; ok {
				what := "a file here"
				if strings.HasPrefix(held, "\x00") {
					what = "a file in the zip"
				}
				skip(name, "clash", what+" has the name of one of its folders")
				clash = true
				break
			}
		}
		if clash {
			continue
		}
		if level := fileLock(readOnly, p); blocks(level, who) {
			skip(name, "locked", "the folder's settings make it read-only for you")
			continue
		}
		unpacked += int64(f.UncompressedSize64)
		if unpacked > maxImportBytes {
			return result, problem(413, "payload_too_large", fmt.Sprintf("The zip unpacks to more than %d MB; send the vault in smaller zips.", maxImportBytes>>20))
		}
		taken[lower] = "\x00" + p
		for _, f := range folderChain(p) {
			folders[strings.ToLower(strings.TrimSuffix(f, "/"))] = true
		}
		entries = append(entries, importEntry{file: f, path: p})
	}
	// Read each file: text stays text; the rest becomes a virtual file.
	spaceVirtual := virtualSpaceBytes(files, "")
	kept := entries[:0]
	for _, e := range entries {
		name := strings.TrimPrefix(e.path, folder)
		body, err := readZipFile(e.file)
		if err != nil {
			skip(name, "type", "could not be unpacked: the zip is damaged here")
			continue
		}
		if textContent(body) && int64(len(body)) <= r.limits.MaxFileBytes {
			e.text = body
		} else if out, _, ok := convertUnicode(body); ok && int64(len(out)) <= r.limits.MaxFileBytes {
			e.text = out
		} else if !virtualOK {
			if textContent(body) {
				skip(name, "size", fmt.Sprintf("larger than a file may be here (%d bytes)", r.limits.MaxFileBytes))
			} else {
				skip(name, "type", "not text, and this server keeps no other files")
			}
			continue
		} else if spaceVirtual+int64(len(body)) > maxVirtualPerSpace {
			skip(name, "space", fmt.Sprintf("would take the space's pictures and other files over %d GB", maxVirtualPerSpace>>30))
			continue
		} else {
			info, err := s.storeVirtual(ctx, r, e.path, body, "", "")
			if err != nil {
				// The bucket refused or is out of reach: the text files still come in, and the
				// same zip sent again adds what is missing.
				skip(name, "stored", "could not be stored just now; send the zip again later to add it")
				continue
			}
			spaceVirtual += info.Size
			e.info = info
		}
		kept = append(kept, e)
	}
	entries = kept
	if len(entries) == 0 {
		result.OldState, result.NewState = head, head
		sortSkipped(result.Skipped)
		return result, nil
	}
	value, err := s.queued(ctx, r, func() (any, error) {
		head, files, err := r.snapshot(ctx, "")
		if err != nil {
			return nil, err
		}
		texts := map[string]string{}
		var changes []commitChange
		var paths []string
		lowerNow := map[string]bool{}
		for p := range files {
			lowerNow[strings.ToLower(p)] = true
		}
		out := result
		out.Skipped = append([]VaultSkipped(nil), result.Skipped...)
		for _, e := range entries {
			if lowerNow[strings.ToLower(e.path)] {
				out.Skipped = append(out.Skipped, VaultSkipped{Path: strings.TrimPrefix(e.path, folder), Why: "exists", Reason: "already here; nothing was replaced"})
				continue
			}
			id, err := randomHex(16)
			if err != nil {
				return nil, err
			}
			rec := record{File: File{ID: id, Path: e.path, Deletable: true}}
			if e.text != nil {
				texts[e.path] = string(e.text)
				rec.Bytes = int64(len(e.text))
				if isMarkdownPath(e.path) {
					out.Notes++
				}
			} else {
				info := e.info
				pointer := info.pointer()
				rec.Virtual = &info
				rec.Bytes = int64(len(pointer))
				texts[e.path] = pointer
				out.Attachments++
			}
			files[e.path] = rec
			changes = append(changes, commitChange{id, "create", e.path})
			paths = append(paths, e.path)
			out.Imported++
		}
		if len(paths) == 0 {
			out.OldState, out.NewState = head, head
			return out, nil
		}
		github, err := r.githubFolders(ctx, files, nil)
		if err != nil {
			return nil, err
		}
		added, err := addFolderFiles(files, texts, github, r.rootAgents, paths...)
		if err != nil {
			return nil, err
		}
		changes = append(changes, added...)
		if len(files) > r.limits.MaxFiles {
			return nil, problem(507, "storage_limit", fmt.Sprintf("The space holds at most %d files; with this vault it would hold %d. Import part of the vault, or make room first.", r.limits.MaxFiles, len(files)))
		}
		var textBytes int64
		for _, f := range files {
			textBytes += f.Bytes
		}
		if textBytes > r.limits.MaxCurrentTextBytes {
			return nil, problem(507, "storage_limit", fmt.Sprintf("The space holds at most %d MB of text; with this vault it would hold %d MB. Import part of the vault, or make room first.", r.limits.MaxCurrentTextBytes>>20, textBytes>>20))
		}
		where := strings.TrimSuffix(folder, "/")
		if where == "" {
			where = "the top of the space"
		}
		state, err := r.commitFiles(ctx, head, files, texts, nil, changes, fmt.Sprintf("Import from Obsidian: %d files into %s", out.Imported, where))
		if err != nil {
			return nil, err
		}
		out.OldState, out.NewState = head, state
		return out, nil
	})
	if err != nil {
		return result, err
	}
	out := value.(ImportResult)
	sortSkipped(out.Skipped)
	return out, nil
}

func sortSkipped(skipped []VaultSkipped) {
	sort.SliceStable(skipped, func(i, j int) bool { return skipped[i].Path < skipped[j].Path })
}

// readZipFile unpacks one file, never more than it says it holds.
func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	body, err := io.ReadAll(io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if err != nil {
		return nil, err
	}
	if uint64(len(body)) != f.UncompressedSize64 {
		return nil, errors.New("size differs from the zip's directory")
	}
	return body, nil
}

// serveImport handles POST .../import?folder= with a zip as the body.
func (h *httpAdapter) serveImport(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	for k, values := range q {
		if k != "folder" || len(values) != 1 {
			err = errors.New("unknown")
		}
	}
	if err != nil {
		sendError(w, invalid("Send folder (ending in /, or empty for the top of the space) once, and the zip as the body."))
		return
	}
	if kind := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0])); kind != "application/zip" && kind != "application/x-zip-compressed" && kind != "application/octet-stream" {
		sendError(w, problem(415, "invalid_request", "Send the vault as a zip (Content-Type: application/zip)."))
		return
	}
	allowLong(w, maxTransferTime)
	ctx, cancel := context.WithTimeout(r.Context(), maxTransferTime)
	defer cancel()
	spooled, err := spoolUpload(uploadDir(repo), http.MaxBytesReader(w, r.Body, maxImportZipBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			sendError(w, problem(413, "payload_too_large", fmt.Sprintf("A zip may be at most %d MB; send a bigger vault in parts (Slate Viewer does this for you).", maxImportZipBytes>>20)))
		} else {
			sendError(w, invalid("Could not read body."))
		}
		return
	}
	defer spooled.close()
	zr, err := zip.NewReader(spooled.file, spooled.size)
	if err != nil {
		sendError(w, invalid("The body is not a zip file this server can read (zips over 4 GB or split zips aren't supported)."))
		return
	}
	result, err := h.service.importVault(ctx, repo, space, q.Get("folder"), zr)
	if err != nil {
		sendError(w, err)
		return
	}
	code := 200
	if result.Imported > 0 {
		code = 201
	}
	sendJSON(w, code, result)
}
