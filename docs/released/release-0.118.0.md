# Core 0.118.0: reset the public space every night from one of your spaces

Prepared 2026-12-05 by Claude (thread "Reset the public demo space nightly").
Tier: Core. Built on Core 0.117.0; the next Company release carries it. Guide: docs/space-reset.md.

- spaces.json `reset` on a spaces.json space: `{"from": "owner/slug", "every": "day 03:00", "timezone": "..."}`.
  The space becomes a copy of the owned space at that time: files, folder settings (without `actions` and
  `services`), virtual files' content (copied once into `files/c-<name>/` in the bucket), and every database.
  It gets a fresh one-commit history each time, so visitors' changes vanish and Git storage stays flat.
- spaces.json spaces can now read virtual files that a reset copied in; visitors' uploads stay refused. The
  daily virtual files sweep covers them.
- `metatrash spaces reset <name>` asks the running service for a reset now.
- Folder actions, agent schedules and form filing don't run in the public space (it has no owner), so the
  Grandiose Bridges front desk and morning shift stay quiet there.

**Database**: no change. **Grants**: no change. **Config**: optional `reset` key in spaces.json. Add it only after
the 0.118.0 binary runs: an older binary refuses unknown keys and won't start.

## Turning it on (ip-172-31-16-53, after the release that carries Core 0.118.0 is installed and checked)

The first reset replaces everything now in the public space (old recipes, questions, Claude notes, smoke tests).
This block keeps a zip of it first, adds the setting with a backup of spaces.json, restarts, and asks for a reset now.

```bash
bash -euo pipefail <<'EOF2'
sudo -u metatrash /usr/local/bin/metatrash version
sudo install -d -m 0750 -o metatrash -g metatrash /var/backups/metatrash-public
sudo -u metatrash /usr/local/bin/metatrash spaces export public /var/backups/metatrash-public/public-before-reset-$(date -u +%Y%m%dT%H%M%SZ).zip -data /var/lib/metatrash
sudo cp -p /etc/metatrash/spaces.json /etc/metatrash/spaces.json.before-reset-$(date -u +%Y%m%dT%H%M%SZ)
sudo python3 -B - <<'PY'
import json
p = "/etc/metatrash/spaces.json"
c = json.load(open(p))
c["spaces"]["public"]["reset"] = {"from": "dave-zap/grandiose-bridges", "every": "day 03:00", "timezone": "Pacific/Auckland"}
open(p, "w").write(json.dumps(c, indent=2) + "\n")
print(json.dumps(c["spaces"]["public"], indent=2))
PY
sudo /usr/local/bin/metatrash check -config /etc/metatrash/spaces.json -keys /etc/metatrash/keys.json -data /var/lib/metatrash
sudo systemctl restart metatrash
sleep 5
sudo -u metatrash /usr/local/bin/metatrash spaces reset public -data /var/lib/metatrash
sleep 45
sudo journalctl -u 'metatrash*' --since '-3 min' --no-pager | grep 'space reset' || true
EOF2
```

Expect two `space reset:` lines: `public from dave-zap/grandiose-bridges, next at ...T03:00:00+13:00`, then
`public from dave-zap/grandiose-bridges at <state>: N files (V virtual, C objects copied), D databases, 0 record
pointers left out; next at ...`. If it says `failed`, the reason follows; it tries again in 15 minutes.

## Your checks

1. Open https://collumii.com/spaces/public/ signed out: it shows Grandiose Bridges (dashboard.md), with the logo
   and campaign pictures under Marketing/material/images/.
2. Signed in, edit a page and delete a picture in the public space, then run
   `sudo -u metatrash /usr/local/bin/metatrash spaces reset public -data /var/lib/metatrash`. Within a minute the
   page and picture are back, and History shows one commit "Reset from dave-zap/grandiose-bridges at ...".
3. A data card or `execute_sql` on the public space reads `order_history` and `service_history`.
4. To turn it off: remove `"reset"` from the public space in /etc/metatrash/spaces.json and restart. The space
   keeps what it has.

To undo the first reset's wipe, the zip in /var/backups/metatrash-public/ holds the old public space.

**Tested** (Linux, Go 1.25): `go test ./...` (without MariaDB), including the new `TestSpaceReset`,
`TestSpaceResetSetting` and `TestNextReset`; `go vet`, `gofmt` clean.
