# Core 0.135.0: AccountDeleting hook, one sender per inbound email, mtsync status retry

Prepared 2026-12-11 by Claude (thread "Fix the roadmap items for Sunday's release"). Tier: Core. Built on Core 0.134.0
(Obsidian parity release E). With Slate Viewer 0.92.0, in Company 0.96.123 (installed straight after 0.96.122).

- `extension/extension.go`: `Hooks.AccountDeleting func(ctx, userID) error`.
- `internal/service/billing_gates.go`: the extensions' hooks are collected and asked in turn (`accountDeletingFunc`).
  `account_database.go`, `extensions.go`: the account store holds the hook; `account_delete.go` asks it after the
  owned-spaces check, before recording the deletion; time limit 40 s.
- `internal/service/email_parse.go`: `senders` lists every address in every `From:` header; `from` is set only when
  there is exactly one. `email_in.go`: block list against every sender; an allow-listed folder refuses a message with
  more than one.
- `cmd/mtsync/registry.go`: `readStatus` tries up to four times, 25 ms apart and growing, unless the file is missing.

**Database**: none. **Config**: none.

**Behaviour change**: an extension can refuse an account deletion (Company 0.96.123 refuses when a Paddle subscription
can't be cancelled, with a message saying what to do). An inbound email naming more than one sender no longer reaches a
folder that allows only certain senders.

**Tested** (Linux, Go 1.27.5): vet, `go test ./...` with MariaDB.

## Checks after release

- `journalctl -u 'metatrash*' --since today | grep -i 'account deleting'`: nothing unless an extension refused a delete.
