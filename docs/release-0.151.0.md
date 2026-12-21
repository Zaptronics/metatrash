# Metatrash 0.151.0: sign-in holds up under attack and restarts, and you can replace your authenticator app

Prepared 2026-12-21 by Claude (thread "Let people change data without editing the page", Dave's go on the sign-in
hardening). Tier: **Core**: everyone running their own server needs sign-in to stand up to floods and deploys. On top
of 0.150.0.

## What changes

- **Sign-up floods can't stop sign-ins.** Emailed codes to addresses that already have an account draw on their own
  day's budget (300), apart from codes to new addresses (sign-up and new-address codes, still 100). Before, one
  shared 100 a day meant anyone with a few IP addresses could ask for codes for made-up addresses until nobody could
  sign in by email until midnight UTC. With the sign-up budget spent, a new address gets the usual "check your
  email" page but no email (answering "rate limited" for new addresses alone would tell anyone which addresses have
  accounts), and the journal says `mail budget used up: no more sign-up codes are sent until 00:00 UTC (sign-in codes
  still are)`. Confirming it's you in Settings uses the sign-in budget. Per-address (3 an hour) and per-IP (10 an
  hour) limits are unchanged.
- **Attempt budgets survive a restart** (security review 2026-10-31, F7). Authenticator-app and recovery-code
  guesses, mail budgets and every other rate limit are written to `rate-limits.json` in the data folder every 30
  seconds while something changed, and at stop, and read back at start. Before, every restart gave every address a
  fresh day of guesses.
- **The accounts secret is kept** in `account-secret` in the data folder (created at first start, readable by the
  service alone). It was new at every start, which threw away everything signed with it.
- **A deploy no longer breaks sign-ins and app connections in progress.** A clean stop writes what is waiting to
  `signin-state.json`: emailed codes (with their attempt counts), spent proof-of-work and passkey challenges, and app
  connections half way through (Claude or ChatGPT asking to connect: the pending request, a decision just made, and
  authorization codes not yet exchanged). The next start reads it and deletes it, so nothing in it can be used twice.
  After a crash there is no file and what was waiting is lost as before; challenges from before that start are then
  refused, because the record of which were spent is gone.
- **Signing in no longer holds up other requests** (F4, the rest of it). Checking an emailed code, a passkey, an
  authenticator code or a recovery code took the lock every signed-in request shares and kept it while the database
  looked up and created the account and stored the session. Now the lock is held only to read and spend the code and
  to reserve the session; the database work runs after it is released.
- **Replace your authenticator app** (Settings > Security > Authenticator app > Replace…). After confirming it's you,
  a new QR code and key show while the current app keeps working. A code from the new app swaps it in; codes from the
  old one stop working, your other devices are signed out (as when removing a method) and you get the usual notice
  email ("A sign-in method was replaced ..."). Cancel keeps the current app. The new key waits in memory for 15
  minutes; a restart drops it and you choose Replace again. Before, the only way was Remove, then set up again, with
  the account left without the app in between.

- **Change the server's authenticator-app key without breaking anyone's app.** New setting `totpOldKeyFiles` in
  the accounts config (up to 4 files). To change the key: write a new one (`openssl rand -hex 32 >
  /etc/metatrash/totp-key-2026`, mode 0600, owned by the service user), point `totpKeyFile` at it, list the old file
  in `totpOldKeyFiles` and restart. At start every secret that opens only with an old key is sealed again under the
  new one (dates and last-used step kept) and the journal says `totp-keys resealed=N unreadable=M`. Once a start
  shows `resealed=0 unreadable=0`, remove `totpOldKeyFiles` and delete the old file. Before, a new key file made
  every stored secret unreadable, so every authenticator app stopped working.

## Server notes

- New files in the data folder (`/var/lib/metatrash`): `account-secret`, `rate-limits.json`, `signin-state.json`
  (the last only between a clean stop and the next start). The service creates them; no step needed.
- No configuration change needed (`totpOldKeyFiles` only when changing the key) and no database change (Replace swaps the app's row in one transaction with the grants the service
  already has).
- Rollback to 0.150.0 is safe: it ignores the new files. A later upgrade drops anything in them that has expired.
  (After changing the TOTP key, roll back only with `totpKeyFile` still pointing at the new key.)

## Tests

`TestVerifyReleasesLockDuringAccountLookup`, `TestStartSessionBoundsWithoutLock`, `TestRateLimitsSurviveRestart`,
`TestSignInCodesOutliveSignUpFlood`, `TestSignInStateSurvivesCleanRestart`, `TestReplaceAuthenticatorApp`,
`TestRotateTOTPKey`; the whole
`internal/service` suite against MariaDB.

## Checks on a server

- `ls -l /var/lib/metatrash/account-secret /var/lib/metatrash/rate-limits.json`: both `-rw-------`, owned by the
  service user (rate-limits.json appears within 30 seconds of the first sign-in attempt).
- `systemctl restart metatrash` then `journalctl -u metatrash -n 50 | grep -E 'rate-limits loaded|signin-state restored'`.
- Browser: start connecting Claude to the server, restart the service at the consent page, then press Connect: it
  goes through (before: "This request expired").
- Browser: Settings > Security > Authenticator app > Replace…, add the new key to the app, enter its code: notice
  "Authenticator app replaced ..."; the old entry's codes no longer confirm.
