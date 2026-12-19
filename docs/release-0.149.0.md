# Metatrash 0.149.0: the public space's own name and address, and usernames for new accounts

Prepared 2026-12-20 by Claude (thread "Help new users get started"). Tier: **Core**: anyone running their own
instance may want to call their public space something else, and every new account needs a username before it can
have a space. On top of 0.148.0, which rides the same site release.

## What changes

- **The public space's name and address.** In `spaces.json` the `public` space may now have:

  ```json
  "public": { "...": "...", "title": "Collumii demo", "address": "demo" }
  ```

  `title` is one line of at most 80 characters. `address` must be a valid lowercase username. With an address the
  website shows the space at `/spaces/demo/…`, and `/spaces/public/…` answers 301 to the same page (query kept), so
  every old link still works. Inside, the space is still `public`: the site API (`/api/v1/site/spaces/public/…`),
  apps, MCP and spaces.json keep that name. The title names the space in page titles, `llms.txt`, the space list
  and connected AI apps. The address becomes a reserved username. Only `public` may have these keys.
- **Usernames for new accounts.** A new account has no username, and without one it has no space of its own.
  - `GET /api/v1/site/account/username` answers `{"username"}`, or `{"suggestion"}`: a free name made from the email
    address (`dave.smith+news@…` suggests `dave-smith`, then `dave-smith-2`…).
  - `POST /api/v1/site/account/username/check` `{"username"}` answers `{"available": true}` or `{"available": false,
    "message", "suggestions"}` with up to three free names close to the one typed (tidied, then numbered).
  - Abuse limits: only an account that has no username yet may check (409 `username_chosen` after); at most 30
    checks per account and 100 per IP address in 10 minutes (429). Choosing a username is not a check and has its
    own limits, so Next still works when the checks have run out.
  - The site session answers `needsUsername: true` until a username is chosen. Slate Viewer 0.103.0 then opens its
    getting-started wizard.
- No database change. No new configuration needed.

## Order of steps (important)

Add `title` and `address` to spaces.json only **after** 0.149.0 is installed and running, then restart the service.
Before rolling back to an older version, take them out again: older versions refuse unknown keys in spaces.json and
would not start. Before adding `address`, check that no account already has that username:

```
mysql -e "SELECT id FROM metatrash_users WHERE username = 'demo'" <database>
```

(no rows wanted).

## Check

- `curl -sI https://<site>/spaces/public/` answers `301` with `Location: /spaces/demo/`.
- `curl -s https://<site>/spaces/demo/llms.txt | head -1` names the title.
- A new account signing in on the website sees the getting-started wizard (Slate Viewer 0.103.0).

## Tests

`TestPublicSpaceAddressAgainstDatabase`, `TestUsernameSuggestionAgainstDatabase`, `TestUsernameBase`,
`TestPublicAddressConfig`.
