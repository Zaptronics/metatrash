package service

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"metatrash.com/metatrash/extension"
)

// The short sign-up page (/login/start, 0.147.0): only the email box, for
// someone who just pressed a "start" button, with a link to the full page.
func TestLoginStartPage(t *testing.T) {
	s, code, _ := testAccounts(t)
	h := &httpAdapter{service: s}
	call := func(method, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "https://metatrash.com"+path, strings.NewReader(form.Encode()))
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", "https://metatrash.com")
		}
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		if !h.serveAccounts(w, r, "test-client") {
			t.Fatal("route not handled")
		}
		return w
	}
	cookieOf := func(w *httptest.ResponseRecorder) *http.Cookie {
		for _, c := range w.Result().Cookies() {
			if c.Name == loginCookie && c.MaxAge > 0 {
				return c
			}
		}
		t.Fatal("no login cookie")
		return nil
	}
	startPage := func(w *httptest.ResponseRecorder, status int, title, note string) string {
		t.Helper()
		body := w.Body.String()
		if w.Code != status {
			t.Fatalf("status %d, want %d\n%s", w.Code, status, body)
		}
		for _, want := range []string{"<h1>" + title + "</h1>", "<p>" + note + "</p>", "<title>" + title + " — Metatrash</title>", `name="start" value="1"`, `Already have an account? <a href="/login">Sign in</a>`, "Email me a code"} {
			if !strings.Contains(body, want) {
				t.Fatalf("start page lacks %q:\n%s", want, body)
			}
		}
		for _, not := range []string{"Sign in or register", "Other ways to sign in", "recovery code", "authenticator app", "data-passkey-get", "Invited to a space?"} {
			if strings.Contains(body, not) {
				t.Fatalf("start page shows %q", not)
			}
		}
		return body
	}

	first := call("GET", "/login/start", nil)
	body := startPage(first, 200, startTitle, startNote)
	browser := cookieOf(first)

	// The full page is unchanged.
	full := call("GET", "/login", nil).Body.String()
	if !strings.Contains(full, "Sign in or register") || !strings.Contains(full, "Other ways to sign in") || strings.Contains(full, `name="start"`) {
		t.Fatal("full sign-in page changed")
	}

	// A form that fails shows the short page again, with the problem.
	bad := loginSendForm(t, body, "not-an-address")
	bad.Set("start", "1")
	w := call("POST", "/login/send", bad, browser)
	startPage(w, w.Code, startTitle, startNote)
	if *code != "" || !strings.Contains(w.Body.String(), `class="problem" role="alert"`) {
		t.Fatalf("bad address: code %q\n%s", *code, w.Body.String())
	}

	// So does one left open past its cookie, keeping the address.
	late := loginSendForm(t, body, "late@example.com")
	late.Set("start", "1")
	w = call("POST", "/login/send", late)
	startPage(w, 403, startTitle, startNote)
	if !strings.Contains(w.Body.String(), `value="late@example.com"`) || *code != "" {
		t.Fatal("expired short form lost the address or sent a code")
	}

	// Sending works and goes on to the code card, as from the full page.
	fresh := call("GET", "/login/start", nil)
	form := loginSendForm(t, fresh.Body.String(), "new@example.com")
	form.Set("start", "1")
	if w := call("POST", "/login/send", form, cookieOf(fresh)); w.Code != 303 || *code == "" {
		t.Fatalf("send from the short page: %d %s", w.Code, w.Body.String())
	}
	if w := call("GET", "/login/start", nil, cookieOf(fresh)); !strings.Contains(w.Body.String(), "Check your email.") || strings.Contains(w.Body.String(), `name="start"`) {
		t.Fatalf("code card not shown after sending:\n%s", w.Body.String())
	}

	// A start field anywhere else is still refused.
	other := call("POST", "/login/verify", url.Values{"code": {"123456"}, "csrf": {browser.Value}, "start": {"1"}}, browser)
	if other.Code != 400 {
		t.Fatalf("start on verify: %d", other.Code)
	}

	// RedirectToStart remembers the page asked for, like RedirectToLogin.
	var x extension.HTTP = extensionHTTP{h: h}
	starter, ok := x.(extension.SignUp)
	if !ok {
		t.Fatal("the extension HTTP has no RedirectToStart")
	}
	rec := httptest.NewRecorder()
	starter.RedirectToStart(rec, httptest.NewRequest("GET", "https://metatrash.com/spaces/x/", nil))
	if rec.Code != 303 || rec.Header().Get("Location") != "/login/start" {
		t.Fatalf("redirect: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	remembered := false
	for _, c := range rec.Result().Cookies() {
		remembered = remembered || c.Name == returnCookie && c.MaxAge > 0
	}
	if !remembered {
		t.Fatal("RedirectToStart did not remember the page")
	}
}

// A brand gives the short page its own heading and line.
func TestLoginStartPageBrand(t *testing.T) {
	s, _, _ := testAccounts(t)
	b := extension.Brand{Name: "Collumii", StartTitle: "Start your free trial", StartNote: "No password or card needed."}
	if err := validBrand(b); err != nil {
		t.Fatal(err)
	}
	s.brand = &b
	h := &httpAdapter{service: s}
	w := httptest.NewRecorder()
	h.serveAccounts(w, httptest.NewRequest("GET", "https://metatrash.com/login/start", nil), "test-client")
	body := w.Body.String()
	for _, want := range []string{"<h1>Start your free trial</h1>", "<p>No password or card needed.</p>", "<title>Start your free trial — Collumii</title>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("branded start page lacks %q:\n%s", want, body)
		}
	}
	b.StartNote = "two\nlines"
	if validBrand(b) == nil {
		t.Fatal("a start note over two lines was accepted")
	}
}
