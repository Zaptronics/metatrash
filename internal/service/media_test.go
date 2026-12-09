package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A page's clips (0.127.0): path?raw sends sound and video as themselves,
// typed by name, sandboxed, in the byte ranges a player asks for, from Git
// and from the bucket alike.
func TestRawClips(t *testing.T) {
	w, _, objects, _ := webWorld(t)
	ctx := context.Background()
	s := w.s
	pub := s.repos["public"]
	if pub == nil {
		t.Fatal("no public space")
	}
	h := &httpAdapter{service: s}
	get := func(target string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if strings.HasPrefix(target, "HEAD ") {
			method, target = "HEAD", strings.TrimPrefix(target, "HEAD ")
		}
		r := httptest.NewRequest(method, "https://metatrash.com"+target, nil)
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		res := httptest.NewRecorder()
		if !h.serveBrowser(res, r, "192.0.2.13") {
			t.Fatalf("%s not served", target)
		}
		return res
	}
	sandboxed := func(name string, res *httptest.ResponseRecorder, kind string) {
		t.Helper()
		if got := res.Header().Get("Content-Type"); got != kind {
			t.Errorf("%s: Content-Type %q, want %q", name, got, kind)
		}
		if !strings.Contains(res.Header().Get("Content-Security-Policy"), "sandbox") || res.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: not sandboxed: %v", name, res.Header())
		}
		if res.Header().Get("Accept-Ranges") != "bytes" || !strings.HasPrefix(res.Header().Get("Cache-Control"), "private") {
			t.Errorf("%s: %v", name, res.Header())
		}
	}

	// A clip kept in Git.
	clip := "fake mp4 bytes: 0123456789abcdefghij"
	head, err := pub.head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.dispatchRepository(ctx, pub, "public", "write", Input{Path: "clips/hello.mp4", Text: &clip, IfInState: head}); err != nil {
		t.Fatal(err)
	}
	_, files, err := pub.snapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	etag := `"` + files["clips/hello.mp4"].Blob + `"`
	whole := get("/spaces/public/clips/hello.mp4?raw")
	if whole.Code != 200 || whole.Body.String() != clip || whole.Header().Get("ETag") != etag {
		t.Fatalf("whole clip: %d %q %v", whole.Code, whole.Body, whole.Header())
	}
	sandboxed("whole clip", whole, "video/mp4")
	part := get("/spaces/public/clips/hello.mp4?raw", "Range", "bytes=16-25")
	if part.Code != 206 || part.Body.String() != clip[16:26] || part.Header().Get("Content-Range") != "bytes 16-25/"+strconv.Itoa(len(clip)) {
		t.Fatalf("range: %d %q %v", part.Code, part.Body, part.Header())
	}
	sandboxed("range", part, "video/mp4")
	if res := get("/spaces/public/clips/hello.mp4?raw", "Range", "bytes=500-"); res.Code != 416 {
		t.Errorf("range past the end: %d", res.Code)
	}
	if res := get("/spaces/public/clips/hello.mp4?raw", "If-None-Match", etag); res.Code != 304 {
		t.Errorf("unchanged clip: %d", res.Code)
	}
	if res := get("HEAD /spaces/public/clips/hello.mp4?raw"); res.Code != 200 || res.Body.Len() != 0 || res.Header().Get("Content-Length") != strconv.Itoa(len(clip)) {
		t.Errorf("HEAD: %d %d %v", res.Code, res.Body.Len(), res.Header())
	}
	// Sound too; any other file is still not sent by ?raw.
	song := "fake mp3"
	head, _ = pub.head(ctx)
	if _, err := s.dispatchRepository(ctx, pub, "public", "write", Input{Path: "clips/Song.MP3", Text: &song, IfInState: head}); err != nil {
		t.Fatal(err)
	}
	if res := get("/spaces/public/clips/Song.MP3?raw"); res.Code != 200 || res.Body.String() != song {
		t.Errorf("song: %d %q", res.Code, res.Body)
	} else {
		sandboxed("song", res, "audio/mpeg")
	}
	notes := "not a clip"
	head, _ = pub.head(ctx)
	if _, err := s.dispatchRepository(ctx, pub, "public", "write", Input{Path: "clips/notes.txt", Text: &notes, IfInState: head}); err != nil {
		t.Fatal(err)
	}
	if res := get("/spaces/public/clips/notes.txt?raw"); res.Code != 404 {
		t.Errorf("notes.txt?raw: %d", res.Code)
	}

	// A clip kept in the bucket (a virtual file, owned spaces only): typed by
	// its name whatever the uploader said, and a range asks the bucket for
	// only that range.
	big := bytes.Repeat([]byte("0123456789"), 50)
	head, _ = w.repo.head(ctx)
	put, err := s.putVirtual(ctx, w.repo, w.repo.id, "clips/big.webm", head, big, "text/html", "", "")
	if err != nil {
		t.Fatal(err)
	}
	v := *put.File.Virtual
	virtual := func(path string, v VirtualInfo, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", "https://metatrash.com/spaces/dave/hr/"+path+"?raw", nil)
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		res := httptest.NewRecorder()
		h.serveVirtual(res, r, w.repo, path, v, true)
		return res
	}
	whole = virtual("clips/big.webm", v)
	if whole.Code != 200 || !bytes.Equal(whole.Body.Bytes(), big) || whole.Header().Get("ETag") != `"`+v.SHA256+`"` || strings.Contains(whole.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("virtual clip: %d %d bytes %v", whole.Code, whole.Body.Len(), whole.Header())
	}
	sandboxed("virtual clip", whole, "video/webm")
	if len(objects.ranges) != 0 {
		t.Errorf("whole clip read in parts: %v", objects.ranges)
	}
	part = virtual("clips/big.webm", v, "Range", "bytes=480-")
	if part.Code != 206 || !bytes.Equal(part.Body.Bytes(), big[480:]) || part.Header().Get("Content-Range") != "bytes 480-499/500" {
		t.Fatalf("virtual range: %d %q %v", part.Code, part.Body, part.Header())
	}
	if len(objects.ranges) != 1 || objects.ranges[0] != "480-499" {
		t.Errorf("bucket ranges %v, want [480-499]", objects.ranges)
	}
	part = virtual("clips/big.webm", v, "Range", "bytes=0-1")
	if part.Code != 206 || !bytes.Equal(part.Body.Bytes(), big[:2]) {
		t.Errorf("virtual first bytes: %d %q", part.Code, part.Body)
	}
	part = virtual("clips/big.webm", v, "Range", "bytes=100-149", "If-Range", `"`+v.SHA256+`"`)
	if part.Code != 206 || !bytes.Equal(part.Body.Bytes(), big[100:150]) {
		t.Errorf("virtual closed range: %d %q", part.Code, part.Body)
	}
	if want := []string{"480-499", "0-1", "100-149"}; strings.Join(objects.ranges, " ") != strings.Join(want, " ") {
		t.Errorf("bucket ranges %v, want %v", objects.ranges, want)
	}
	// If-Range naming another version: the whole clip, read whole.
	whole = virtual("clips/big.webm", v, "Range", "bytes=0-1", "If-Range", `"old"`)
	if whole.Code != 200 || !bytes.Equal(whole.Body.Bytes(), big) || len(objects.ranges) != 3 {
		t.Errorf("stale If-Range: %d %d bytes, ranges %v", whole.Code, whole.Body.Len(), objects.ranges)
	}
	if res := virtual("clips/big.webm", v, "Range", "bytes=900-"); res.Code != 416 {
		t.Errorf("virtual range past the end: %d", res.Code)
	}
	// A virtual picture is sent as before.
	head, _ = w.repo.head(ctx)
	still, err := s.putVirtual(ctx, w.repo, w.repo.id, "clips/still.png", head, testPNG, "image/png", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if res := virtual("clips/still.png", *still.File.Virtual); res.Code != 200 || res.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(res.Header().Get("Content-Disposition"), "inline") {
		t.Errorf("virtual picture: %d %v", res.Code, res.Header())
	}
}

// bucketMedia over a store without ranges skips to the place itself.
func TestBucketMediaWithoutRanges(t *testing.T) {
	data := []byte("abcdefghijklmnopqrstuvwxyz")
	store := plainObjects{&memoryObjects{objects: map[string][]byte{"k": data}}}
	b := &bucketMedia{ctx: context.Background(), store: store, key: "k", size: int64(len(data)), path: "a.mp4"}
	defer b.Close()
	if end, err := b.Seek(0, io.SeekEnd); err != nil || end != int64(len(data)) {
		t.Fatalf("end %d %v", end, err)
	}
	if _, err := b.Seek(20, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 6)
	if n, err := io.ReadFull(b, got); n != 6 || err != nil || string(got) != "uvwxyz" {
		t.Fatalf("read %d %q %v", n, got, err)
	}
	if _, err := b.Seek(-1, io.SeekStart); err == nil {
		t.Error("negative position accepted")
	}
}

// plainObjects hides memoryObjects' openRange, like a store that has none.
type plainObjects struct{ m *memoryObjects }

func (p plainObjects) put(ctx context.Context, key, kind string, body []byte) error {
	return p.m.put(ctx, key, kind, body)
}
func (p plainObjects) get(ctx context.Context, key string) ([]byte, error) { return p.m.get(ctx, key) }
func (p plainObjects) open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	return p.m.open(ctx, key)
}

// openRange asks the bucket for one signed range and takes only a 206 of
// that length (0.127.0).
func TestS3OpenRange(t *testing.T) {
	data := []byte("abcdefghijklmnopqrstuvwxyz")
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if r.URL.Path != "/downloads/files/x/clip" || !strings.Contains(auth, "SignedHeaders=host;range;") {
			http.Error(w, "bad", 403)
			return
		}
		asked = append(asked, r.Header.Get("Range"))
		if r.Header.Get("Range") == "bytes=3-4" {
			w.WriteHeader(http.StatusOK) // a bucket ignoring the range
			w.Write(data)
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()
	store := &s3Store{endpoint: srv.URL, region: "us-west-004", bucket: "downloads", keyID: "key", secret: "secret", http: s3HTTPClient()}
	ctx := context.Background()
	body, err := store.openRange(ctx, "files/x/clip", 20, 25)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	body.Close()
	if string(got) != "uvwxyz" {
		t.Errorf("range %q", got)
	}
	if _, err := store.openRange(ctx, "files/x/clip", 3, 4); err == nil {
		t.Error("took a whole object for a range")
	}
	if _, err := store.openRange(ctx, "files/x/clip", 5, 2); err == nil {
		t.Error("took a backwards range")
	}
	if len(asked) != 2 || asked[0] != "bytes=20-25" {
		t.Errorf("asked %v", asked)
	}
}

func TestClosedRange(t *testing.T) {
	for header, want := range map[string][2]int64{
		"bytes=0-1": {0, 1}, "bytes=10-19": {10, 19}, " bytes=5-5": {5, 5},
		"bytes=10-": {0, -1}, "bytes=-10": {0, -1}, "bytes=0-1,5-6": {0, -1}, "bytes=9-3": {0, -1},
		"bytes=0-100": {0, -1}, "items=0-1": {0, -1}, "": {0, -1}, "bytes=a-b": {0, -1},
	} {
		if start, end := closedRange(header, 100); start != want[0] || end != want[1] {
			t.Errorf("%q: %d-%d, want %d-%d", header, start, end, want[0], want[1])
		}
	}
}
