# Core 0.110.1: organisation admins manage folder actions

Prepared 2026-12-02 by Claude (thread "Build collaborative forms and
workflows", Dave testing Company 0.96.94). Ships in Company 0.96.95. Tier:
Core: acting for an owner account is a Core hook any extension may offer.

**What changed**: `checkActionsWriter` (actions.go) treats someone who acts
for the space's owner (`ownedDB.actsFor`, e.g. an organisation admin) as the
owner, so they may add, change and remove the space's folder actions.
Before, nobody could add owner actions to an organisation's space.

**Database**: no change. **Config**: no new setting.

**Tested**: `TestActingOwnerAgainstDatabase` and the `TestActions*` tests
against MariaDB 10.11 in the laptop VM; `go vet ./internal/service`.
