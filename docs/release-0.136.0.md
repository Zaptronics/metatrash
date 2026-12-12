# Core 0.136.0: mail budgets kept apart, mtsync keeps programs online only, pinned CI

Prepared 2026-12-12 by Claude (thread "Sweep source and infrastructure for security issues"). Tier: Core. Built on
Core 0.135.0. With Slate 0.37.1 and Slate Viewer 0.93.1, in Company 0.96.125.

- `internal/service/signin_http.go`: `actionNoticeBudget` (`mail:action-notice:day`, 100), `actionNoticesPerAccount`
  (5), `transferMailBudget` (`mail:transfer:day`, 100). `agent_runner.go` `actionNoticeRules` reserves the per-action,
  per-account and overall allowances; `space_transfer_http.go` uses `transferMailBudget`. Neither touches
  `mail:global:day`, which is now the sign-in codes' alone.
- `cmd/mtsync/programs.go` (new): `keptOnlineOnly` and `needsInternetMark` by file type. `sync.go`: `pullChange` leaves
  a kept-online file alone (logged once per version); `conflict` keeps the local one. `motw_windows.go` writes
  `Zone.Identifier` (ZoneId=3) after a script or macro document is downloaded; `motw_other.go` does nothing.
- `.github/workflows/*.yml`: actions pinned by SHA. `release.yml` step "Sign mtsync.json" runs
  `go run ./scripts/manifest-sign sign dist/mtsync.json` with secret `MTSYNC_MANIFEST_KEY` (environment `release`).

**Before tagging** (once): make the key on the laptop and store it as the secret; the private key is never written
to disk, the public key goes to a file for Slate Viewer. Company 0.96.125's guide does this (its section 1) and puts
the public key into Slate Viewer's `MANIFEST_KEYS` (`src-tauri/src/updates.rs`) before Viewer 0.93.1 is tagged:

```powershell
go run -C 'C:\Claude\zt\metatrash' ./scripts/manifest-sign new "$env:TEMP\mtsync-manifest.pub" | gh secret set MTSYNC_MANIFEST_KEY --env release --repo Zaptronics/metatrash
```

**Database**: none. **Config**: none.

**Behaviour change**: mtsync no longer downloads programs and shortcuts from a space (they show in the browser). A
script synced to Windows carries Mark of the Web: PowerShell with the RemoteSigned policy refuses to run it unsigned
until it is unblocked (`Unblock-File`), and Office opens macro documents in Protected View with macros blocked.

**Tested** (Linux, Go 1.27.5): vet (linux, windows), darwin build, `go test ./cmd/mtsync`,
`go test ./internal/service -run 'TestNoticesNeverSpendCodeBudget|Transfer|Login|Mail|Agent'`.

## Checks after release

- `journalctl -u 'metatrash*' --since '7 days ago' | grep -c 'mail budget used up'`: 0 expected (it is logged when the
  sign-in codes' 100 a day run out, which folder-action notices can no longer cause).
- On a Windows PC with mtsync 0.136.0: put `test.url` and `run.ps1` in a synced space from the browser; `test.url`
  does not appear in the folder, `run.ps1` does and `Get-Item run.ps1 -Stream Zone.Identifier` shows the stream.
