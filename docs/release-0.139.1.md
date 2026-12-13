# Core 0.139.1: same code as 0.139.0

Prepared 2026-12-13 by Claude (thread "Fix findings from the 0.96.126 test run"). Tier: Core. No code change: a docs
commit (release guide 0.136.0 moved to `docs/released/`) landed on main after v0.139.0, and the release script only
reuses a tag that points at main, so Company 0.96.128 pins v0.139.1. Everything in 0.139.0 holds:
[docs/released/release-0.139.0.md](released/release-0.139.0.md) (settings kept with the account, one new table).

Released by Company's `scripts/release-laptop.ps1 -Version 0.96.128`, which tags v0.139.1 and waits for CI.
