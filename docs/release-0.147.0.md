# Metatrash 0.147.0: a short sign-up page for new visitors

Prepared 2026-12-20 by Claude (thread "Simplify sign-in for free trial starters"). Tier: **Core**: the sign-in page
is Core and anyone running their own instance can point a "start" button at it. On top of 0.146.1
([release-0.146.1.md](release-0.146.1.md)), which has not been released on its own: both ride the same site release.

## What changes

- New page **`/login/start`**: a heading, the email box, "Email me a code", one line, and "Already have an account?
  Sign in", which opens the full sign-in page (`/login`). Nothing else: no passkey, Microsoft, authenticator app or
  recovery code choices, which confused people who had just pressed a "start" button and only needed to give an
  email address.
- Sending the code, the code card and signing in are exactly the full page's. A form that fails (a bad address, a page
  left open past its cookie) shows the short page again with the problem. A signed-in browser goes on as from `/login`.
- A brand sets the heading and line with `StartTitle` and `StartNote` (Collumii: "Start your free trial", "No password
  or card needed."). Without them: "Create your account", "A space of your own. No password needed."
- Extensions send a visitor there with `extension.SignUp`'s `RedirectToStart`, which remembers the page asked for, as
  `RedirectToLogin` does.
- `/login/send` accepts one more form field, `start`. No configuration, no database change. Rollback to 0.146.1 is
  safe: `/login/start` then answers "not found".

## Check

`curl -s https://<site>/login/start | grep -c 'name="start" value="1"'` prints `1`, and the page opened in a browser
shows only the email box, its button and the "Already have an account? Sign in" link.
