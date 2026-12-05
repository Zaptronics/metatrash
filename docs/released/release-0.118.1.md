# Core 0.118.1: `spaces reset` takes -accounts-config; pictures, forms and notices show in the public space

Prepared 2026-12-06 by Claude (thread "Reset the public demo space nightly"). Tier: Core. Built on Core 0.118.0;
the next Company release carries it.

- `metatrash spaces reset <name>` refused `-accounts-config`, which `mt` passes to every `spaces` command. It
  now takes the flag (and doesn't use it). The scheduled resets were never affected.
- Until it is installed, ask for a reset now with:
  `sudo -u metatrash install -d -m 0700 /var/lib/metatrash/resets && sudo -u metatrash touch /var/lib/metatrash/resets/public.now`
- The public space's addresses take `?raw` and `?download` (they answered 400 before), so the pictures on its
  pages show; a virtual file's `?format=md` is its text. Check after install:
  `curl -sI 'https://collumii.com/spaces/public/Marketing/material/images/branding/grandiose-bridges-logo.png?raw'`
  answers 200 with `Content-Type: image/png`.
- The public space's notices and forms show as not done yet (Viewer 0.67.1 asks for them there); acknowledging or
  sending one there answers 403 "This is a demo space, ...". Nothing is recorded.

**Database**, **grants**, **config**: no change.

**Tested** (Linux, Go 1.25): `go test ./...` including `TestSpacesResetTakesAccountsConfig` and `TestSpaceReset`; `gofmt`, `go vet` clean.
