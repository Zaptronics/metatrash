# Metatrash 0.150.0: names that pass as the service are refused, and forms take no card numbers

Prepared 2026-12-20 by Claude (thread "Block lookalike user and space names"). Tier: **Core**: anyone running their
own instance needs to stop people passing as their service; an edition adds its own words through its brand. On top
of 0.149.0.

## Why

Without this, anyone could sign up as `collumii-payments`, make a space called "Accounts", put a form in it that asks
for card details and make the space readable on the web. The page would look like it came from the service.

## What changes

- **Protected names** (package `names`, `internal/service/protected_names.go`). Names are compared by their skeleton:
  lowercase, accents dropped, wide and styled letters made plain, lookalikes made the same (0 and o; 1, i, l and |;
  rn and m; vv and w; Cyrillic and Greek letters drawn like Latin ones), everything but letters removed and doubled
  letters made one. So `Co11umii`, `colummii`, `c-o-l-l-u-m-i-i` and `Сollumii` (Cyrillic С) read as `collumii`.
  - **Brand words** may not be anywhere in a username, a space address or a space name: "Metatrash", the brand's
    `Name`, and the brand's new `ProtectedNames` (Collumii adds "Zaptronics").
  - **Reserved words** (`names.Reserved`: support, billing, security, admin, verify, payments, official, staff and
    others) may not be a whole username: `supp0rt` is refused, `acme-support` is fine.
  - **Invisible characters** (zero-width, direction overrides and other Unicode format characters) are refused in
    new space names.
  - Checked where people choose: the website's username check (and the free names it suggests), choosing a
    username, creating a space. Names already taken are not touched. An admin can still give any name with
    `mt users rename` and `mt spaces rename`, such as the service's own account or spaces.
- **Forms take no card numbers.** A text, textarea or number answer that holds a payment card number (13 to 19
  digits with only spaces or hyphens between, starting as Visa, Mastercard, Amex, Discover, JCB, Diners or UnionPay
  numbers do, and passing the Luhn checksum) is refused: "Don't send a card number in a form. Payments never go
  through a form here, so a form asking for one is not genuine."
- **Console:** `mt names check [-word WORD]... [-json]` lists usernames and spaces already taken that would be
  refused today. It changes nothing.
- No configuration or database change. Rolling back to 0.149.0 is safe.

## Check

On the server, after the install:

```
mt names check -word Collumii -word Zaptronics
```

Expected: only names that are the service's own (for example the docs space), or none. Anything else is worth a
look; rename a trick with `mt users rename` or `mt spaces rename`.

## Tests

`names/names_test.go`, `TestProtectedNames`, `TestProtectedNamesAgainstDatabase`, `TestCheckAnswers` (card cases),
`TestNameFindings`.
