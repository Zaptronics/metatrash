# Core 0.127.0: videos play on the website (YouTube, Vimeo, a space's own clips) and maths

Prepared 2026-12-09 by Claude (thread "Plan Obsidian parity build"). Tier: Core (anyone running their own instance
needs a document's videos and formulas to show). Obsidian parity release A, the Core part; goes with Slate 0.33.0
(Obsidian Markdown, branch `obsidian`) and the Slate Viewer and Company parts of release A, in Company 0.96.117.
Built on Core 0.125.3 (7a61a8e), branch `obsidian-a`. 0.126.0 is not used: rename release 2, which had it, ships
later with a higher number.

Dave's decisions, 2026-12-09: the app page's policy changes in this release so a space's own clips and attachments
play (`media-src 'self' blob:`; other sites' media stay refused), and YouTube and Vimeo play too, as players only
(card "Make YouTube and Vimeo videos play on the website too?", answer "Yes, players only, in release A"): Slate
talks to the players by postMessage and no outside script runs in the page. Slate's own "watched" checkbox for
videos keeps working with both.

## What changes

- `internal/service/app_http.go` `appCSP`: adds `media-src 'self' blob:` and
  `frame-src https://www.youtube-nocookie.com/embed/ https://player.vimeo.com/video/` (`appVideoFrames`). Nothing
  else moves: `script-src 'self'`, no `child-src`/`worker-src`, every other frame falls to `default-src 'none'`
  (so Loom and generic page embeds stay blocked on the website, as before).
- `internal/service/media.go` (new): `rawMediaTypes` (mp4, m4v, mov, webm, ogv, mkv, mp3, m4a, aac, wav, ogg, oga,
  opus, flac, 3gp), `serveMedia` (`http.ServeContent`: Range, If-Range, HEAD, 416; ETag; `private, no-cache,
  no-transform`; the sandbox CSP and nosniff that pictures get; `allowLong` 30 minutes), `bucketMedia` (a
  ReadSeeker over the bucket that opens the object where ServeContent seeks; for one closed range, such as Safari's
  first `bytes=0-1`, only that range: `closedRange`, skipped when If-Range names another version) and
  `streamVirtualMedia`.
- `internal/service/owned_space_http.go` `serveRawFile` (was `serveRawImage`; owned spaces and the public space):
  path?raw sends pictures as before and now clips; other files still 404.
- `internal/service/virtual_http.go` `serveVirtual`: a virtual clip's ?raw goes to `streamVirtualMedia` (inline,
  ranged) instead of the attachment stream. ?download and the `/content` resource are unchanged.
- `internal/service/s3.go`: `open` and the new `openRange` share `stream`; `openRange` sends a signed
  `Range: bytes=start-end` and takes only a 206 of that length. `objectRangeOpener` is optional, like
  `objectFilePutter`.
- `internal/service/browser.go` + `frontend.go`: `/assets/maths/maths.js` and `/assets/maths/maths.css`, the
  bundle's `slate/maths/` when present, else embedded `web/maths/` (copied from Slate 0.33.0's `maths/`, KaTeX
  0.16.47, fonts inlined). `editorUnchanged` gives them an ETag and 304 (Slate asks for them without `?v=`).
- `scripts/build-frontends.ps1`: copies Slate's `maths/` to `internal/service/web/maths` and to Slate Viewer's
  `public/slate/maths`.

**Config / database**: none. Apache passes `/assets/maths/*` and `Range` headers through as it does for everything
else (the vhost proxies every path). Cloudflare: `private` keeps clips out of its cache.

**For the Company part of release A**: the website bundle's `slate/` folder needs Slate's `maths/` next to
`slate.js` (Company `viewer/vite.config.ts` and `release-laptop.ps1` copy it), else the embedded copy serves, which
matches only while Core's `web/maths/` comes from the same Slate.

## Tested (cloud)

- `gofmt -l .` empty, `go vet ./...`, `go build ./...`, `go test -count=1 ./...` (internal/service without the
  MariaDB-only tests).
- New: `TestRawClips` (Git clip whole, a range, past the end 416, If-None-Match 304, HEAD; a song; notes.txt?raw
  still 404; a virtual clip uploaded as text/html sent as video/webm, inline, whole read in one go; `bytes=480-`,
  `bytes=0-1` and `bytes=100-149` read from the bucket as just those ranges; a stale If-Range gets the whole clip;
  a virtual picture as before), `TestClosedRange`, `TestBucketMediaWithoutRanges`,
  `TestS3OpenRange` (signed Range, a bucket ignoring the range refused), `TestAppCSP`, maths in
  `TestSlateAndMermaidAssets` and `TestFrontendEditorIsolation`.
- Slate 0.33.0's `test/video-players-check.mjs` runs Slate under exactly this policy with stand-in YouTube and Vimeo
  players (Playwright routes): the players load, the watched checkbox ticks at the end in Preview and Edit,
  skipping ahead doesn't tick it, a forged message is ignored, and the page loads no other site's script.

**Not tested here** (the cloud can't reach YouTube, Vimeo or collumii.com): the real players. That needs the laptop
or testserver, below.

## Checks after release (testserver first)

```bash
curl -s -D - -o /dev/null https://collumii.com/spaces/public/ | grep -i content-security-policy
curl -s -o /dev/null -w '%{http_code} %{content_type}\n' https://collumii.com/assets/maths/maths.js
curl -s -o /dev/null -w '%{http_code} %{content_type}\n' https://collumii.com/assets/maths/maths.css
```

(A GET: a HEAD request is answered with the short policy of every other answer.) The policy line must show `media-src 'self' blob:` and `frame-src https://www.youtube-nocookie.com/embed/
https://player.vimeo.com/video/`; both maths files answer 200 with `text/javascript` and `text/css`.

In a browser, on a page in a space you own (DevTools console open, no CSP errors expected):

1. `- [>] !video[Safety briefing](https://www.youtube.com/watch?v=aqz-KE-bpKQ)` plays in Preview; play it to the
   end: the "watched" checkbox ticks. Skip ahead instead: it says how much was played without skipping and stays
   unticked. (`!video[title](url)` without `- [>] ` plays with no checkbox.)
2. The same with a Vimeo link (`- [>] !video[Induction](https://vimeo.com/76979871)`).
3. An mp4 kept in the space (`![[clip.mp4]]`) plays and seeks, in Chrome and in Safari; one uploaded through the
   website (a virtual file) too. `![[song.mp3]]` plays. Slate Viewer 0.84.0 (same release) finds the file by name
   anywhere in the space, nearest first, and gives Slate its `?raw` address. (`!video[clip](clip.mp4)` with a
   relative path is not resolved on the website; use `![[clip.mp4]]`.)
4. `$e^{i\pi}+1=0$` and a `$$` block show as formulas.
5. A Loom link shows as a link, not a player (still blocked on the website).
