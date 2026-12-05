# Core 0.118.1: `spaces reset` takes -accounts-config

Prepared 2026-12-06 by Claude (thread "Reset the public demo space nightly"). Tier: Core. Built on Core 0.118.0;
the next Company release carries it.

- `metatrash spaces reset <name>` refused `-accounts-config`, which `mt` passes to every `spaces` command. It
  now takes the flag (and doesn't use it). The scheduled resets were never affected.
- Until it is installed, ask for a reset now with:
  `sudo -u metatrash install -d -m 0700 /var/lib/metatrash/resets && sudo -u metatrash touch /var/lib/metatrash/resets/public.now`

**Database**, **grants**, **config**: no change.

**Tested** (Linux, Go 1.25): `go test ./console` including `TestSpacesResetTakesAccountsConfig`; `gofmt`, `go vet` clean.
