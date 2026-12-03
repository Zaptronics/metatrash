# Metatrash 0.111.0: security fixes from the source audit

Prepared 2026-12-03 by Claude (thread "Fix the security audit findings"). Tier: Core.
Findings F-02, F-04, F-05 and the site copy of F-01 from the audit of 2026-12-03.

## What changes for people

- A member (or guest, or their agent) who writes a folder's settings can no longer add a GitHub
  service or point an existing one at another repository, branch or push mode. They get
  "only the space owner can connect a folder to a GitHub repository ...". The owner, or an
  organisation admin for an organisation's space, still can. Pull, push and removing the service
  are unchanged.
- An email folder with an `allow` list now refuses mail that doesn't prove its sender: DMARC must
  pass, or (domain without DMARC) DKIM must pass with signatures only by the sender's domain.
  Mail from domains with neither, and mail from a drop that sends no `X-Metatrash-Checks`, is
  refused with 403 `sender_refused`. Folders without an allow list take mail as before.
- web_fetch and custom agent endpoints refuse NAT64, 6to4 and the reserved ranges, as OAuth client
  metadata already did.

## Files

- `internal/service/services_writer.go` (new), `service.go`: `checkServicesWriter`.
- `internal/service/email_in.go`, `email_parse.go`: `senderProven`, `dkimDomains`.
- `internal/service/agent_store.go`, `web_fetch.go`, `oauth_clients.go`: `publicAddress` only.
- `internal/service/web/slate.js`: the alt fix in the site's own Slate copy.
- Tests: `services_writer_test.go`, `public_address_test.go` (new), `email_in_test.go`.
- `README.md`, `docs/email.md`, `CHANGELOG.md`, `assets.go` (0.111.0).

## Checks

- Claude ran `go test ./...` on Linux (no MariaDB: the database tests skip); see the thread.
- On the test server: as a member of an owned space, write a folder's `.metatrash.json` with
  `{"services":[{"type":"github","repo":"<owner>/<other repo>"}]}`: refused. As the owner: saved.
- Send an email from an allowed address of a domain without DMARC and DKIM: refused. From
  `no-reply@sns.amazonaws.com` (DMARC pass): filed.
