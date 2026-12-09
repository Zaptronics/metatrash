package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	pathpkg "path"
	"strconv"
	"strings"
	"time"
)

// Sound and video a page plays (0.127.0, Slate 0.33.0's ![[clip.mp4]],
// <video> and <audio>): a space's file?raw sends a clip as itself, inline, in
// the byte ranges the player asks for, so it can start before the end has
// arrived and seek (Safari plays nothing without ranges). The app page's CSP
// lets media in from this site only (appCSP's media-src).

// rawMediaTypes are the clips path?raw sends, by name. The type comes from
// the name, never from what an uploader said; with nosniff and a sandbox CSP,
// a file named .mp4 can't become a page on this site whatever it holds.
var rawMediaTypes = map[string]string{
	".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
	".ogv": "video/ogg", ".mkv": "video/x-matroska",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".wav": "audio/wav",
	".ogg": "audio/ogg", ".oga": "audio/ogg", ".opus": "audio/ogg", ".flac": "audio/flac", ".3gp": "audio/3gpp",
}

// rawMediaType is the type path?raw sends a clip as, by its name.
func rawMediaType(path string) (string, bool) {
	kind, ok := rawMediaTypes[strings.ToLower(pathpkg.Ext(path))]
	return kind, ok
}

// serveMedia answers a player: the whole clip, or the range it asked for
// (http.ServeContent handles Range, If-Range, HEAD and 416). etag names the
// content (its Git blob or SHA-256), so the browser can check its copy.
func serveMedia(w http.ResponseWriter, r *http.Request, kind, etag string, content io.ReadSeeker) {
	// A clip plays for as long as it lasts, and the player reads it as it
	// goes: allow longer than a page.
	allowLong(w, maxTransferTime)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", kind)
	// private: a space's clip is never kept by a shared cache; no-cache: the
	// browser asks again each time (a 304 while unchanged), so a reader who
	// loses access loses the clip; no-transform: a proxy sends it as it is.
	w.Header().Set("Cache-Control", "private, no-cache, no-transform")
	w.Header().Set("ETag", `"`+etag+`"`)
	http.ServeContent(w, r, "", time.Time{}, content)
}

// objectRangeOpener streams part of an object, from byte start to byte end,
// both included (0.127.0): the bucket sends only the part a player asked for.
type objectRangeOpener interface {
	openRange(ctx context.Context, key string, start, end int64) (io.ReadCloser, error)
}

// streamVirtualMedia sends a virtual clip (kept in the bucket) to a player.
func (h *httpAdapter) streamVirtualMedia(w http.ResponseWriter, r *http.Request, repo *repository, path string, v VirtualInfo, kind string) {
	store, _ := h.service.spaceFiles()
	if store == nil {
		sendError(w, virtualUnavailable())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), maxTransferTime)
	defer cancel()
	content := &bucketMedia{ctx: ctx, store: store, key: v.key(repo.filesID()), size: v.Size, path: path, rangeEnd: -1}
	defer content.Close()
	// A player's request for one closed range (Safari's first is bytes=0-1)
	// asks the bucket for just that. Not when If-Range names another
	// version: then ServeContent sends the whole clip.
	if ifRange := r.Header.Get("If-Range"); ifRange == "" || ifRange == `"`+v.SHA256+`"` {
		content.rangeStart, content.rangeEnd = closedRange(r.Header.Get("Range"), v.Size)
	}
	serveMedia(w, r, kind, v.SHA256, content)
}

// closedRange is the one closed byte range a Range header asks for
// ("bytes=a-b", b inside the file), or end -1 for anything else (open
// ranges, several, a suffix or nonsense: those read on to the end of the
// file, and ServeContent stops where the answer ends).
func closedRange(header string, size int64) (start, end int64) {
	spec, ok := strings.CutPrefix(strings.TrimSpace(header), "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return 0, -1
	}
	first, last, ok := strings.Cut(spec, "-")
	a, errA := strconv.ParseInt(strings.TrimSpace(first), 10, 64)
	b, errB := strconv.ParseInt(strings.TrimSpace(last), 10, 64)
	if !ok || errA != nil || errB != nil || a < 0 || b < a || b >= size {
		return 0, -1
	}
	return a, b
}

// bucketMedia reads a virtual clip from the bucket as http.ServeContent asks:
// it knows the size without asking the bucket, and opens the object from
// where ServeContent seeks to, so a range costs only that range.
type bucketMedia struct {
	ctx    context.Context
	store  objectStore
	key    string
	size   int64
	path   string
	offset int64
	body   io.ReadCloser
	// rangeStart and rangeEnd are the closed range the request asked for;
	// rangeEnd is -1 when it asked for none (closedRange).
	rangeStart, rangeEnd int64
}

func (b *bucketMedia) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += b.offset
	case io.SeekEnd:
		offset += b.size
	default:
		return 0, errors.New("invalid whence")
	}
	if offset < 0 {
		return 0, errors.New("negative position")
	}
	if offset != b.offset {
		b.Close()
		b.offset = offset
	}
	return offset, nil
}

func (b *bucketMedia) Read(p []byte) (int, error) {
	if b.offset >= b.size {
		return 0, io.EOF
	}
	if b.body == nil {
		body, err := b.open()
		if err != nil {
			// The headers are sent, so the player sees a short answer.
			log.Printf("virtual file %s: clip from byte %d: %v", b.path, b.offset, err)
			return 0, err
		}
		b.body = body
	}
	n, err := b.body.Read(p)
	b.offset += int64(n)
	return n, err
}

func (b *bucketMedia) open() (io.ReadCloser, error) {
	if ranged, ok := b.store.(objectRangeOpener); ok {
		end := b.size - 1
		if b.rangeEnd >= 0 && b.offset == b.rangeStart {
			end = b.rangeEnd
		}
		if b.offset > 0 || end < b.size-1 {
			return ranged.openRange(b.ctx, b.key, b.offset, end)
		}
	}
	body, size, err := b.store.open(b.ctx, b.key)
	if err != nil {
		return nil, err
	}
	if size != b.size {
		body.Close()
		return nil, fmt.Errorf("the bucket holds %d bytes, the file says %d", size, b.size)
	}
	// A store that can't send part of an object: skip to the place.
	if _, err := io.CopyN(io.Discard, body, b.offset); err != nil {
		body.Close()
		return nil, err
	}
	return body, nil
}

func (b *bucketMedia) Close() error {
	if b.body == nil {
		return nil
	}
	err := b.body.Close()
	b.body = nil
	return err
}
