# Core 0.120.0: wipe a space's history; the public demo keeps its source's history

Prepared 2026-12-06 by Claude (thread "Reset the public demo space nightly"). Tier: Core. Built on Core 0.119.0
(d6bfc86); the next Company release carries it. No database, grant or Viewer change.

- `metatrash spaces wipe-history <space> [-before TIME] [-timezone ZONE] [-files PATTERN]` (`mt spaces ...` on the
  server): the running service rewrites the space's history within a minute, keeping its files as they are now.
  The old repository goes to `/var/lib/metatrash/history-backups/`. Guide: docs/space-reset.md "Wiping history".
- History of a file that no commit names (after a reset or a wipe) answers an empty list, not 404
  (`service.go`, Dave 2026-12-06; the public space showed "File or revision not found").
- spaces.json `reset` takes `"history": true`: the reset copies the source's commits, with its own on top.

**After install, on ip-172-31-16-53 only** (the public demo; not needed on testserver):

    mt spaces wipe-history dave-zap/grandiose-bridges
    sleep 45; sudo journalctl -u 'metatrash*' --since '-5 min' | grep 'wipe history'

Then add `"history": true` to public's `reset` in /etc/metatrash/spaces.json (the same file the 0.96.107 guide
edited), restart the service, and run `mt spaces reset public`. The log then shows `space reset: public from
dave-zap/grandiose-bridges ...`, and `sudo -u metatrash git --git-dir=/var/lib/metatrash/repos/public.git
rev-list --count main` is more than 1 once grandiose-bridges has had a change since the wipe (right after the
wipe it is 2: the wipe's commit and the reset's).

**Tested** (Linux, Go 1.25): `go test ./...`; `gofmt`, `go vet` clean.
