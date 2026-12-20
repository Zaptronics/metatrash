package service

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// The public space's own title and address (0.149.0): spaces.json may give
// the public space a "title" (its name on its pages and to apps) and an
// "address" (Collumii: "demo", so its pages are at /spaces/demo/). Inside,
// it stays the space named "public": the site API, agents and the
// repository keep that name, and requests at its address are answered as
// /spaces/public/ ones. Old /spaces/public/ links redirect to the address.

// publicTitle is the public space's name: its configured title, or Core's.
func (s *Service) publicTitle() string {
	if t := s.config.Spaces["public"].Title; t != "" {
		return t
	}
	return brandText(s.brandName(), "Metatrash public space")
}

// publicAddressName is the configured address of the public space, "" for
// none (it is then at /spaces/public/).
func (s *Service) publicAddressName() string {
	if s == nil {
		return ""
	}
	return s.config.Spaces["public"].Address
}

// publicRoot is the public space's top folder as its pages show it, under
// the base path and ending in a slash: /spaces/demo/ or /spaces/public/.
func (h *httpAdapter) publicRoot() string {
	if a := h.service.publicAddressName(); a != "" {
		return h.basePath + "/spaces/" + a + "/"
	}
	return h.basePath + "/spaces/public/"
}

// publicFileURL is fileURL at the public space's own address.
func (h *httpAdapter) publicFileURL(path string) string {
	return strings.TrimSuffix(h.publicRoot(), "/") + strings.TrimPrefix(fileURL(path), "/spaces/public")
}

// publicAlias turns a request at the public space's own address into the
// /spaces/public/ one the handlers answer, and sends a browser that asks for
// /spaces/public/... to the same page at the address (301, query kept).
// done reports that it answered.
func (h *httpAdapter) publicAlias(w http.ResponseWriter, r *http.Request) (_ *http.Request, done bool) {
	address := h.service.publicAddressName()
	if address == "" {
		return r, false
	}
	escaped := r.URL.EscapedPath()
	if rest, ok := strings.CutPrefix(escaped, "/spaces/public"); ok && (rest == "" || rest[0] == '/') {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return r, false
		}
		if rest == "" {
			rest = "/"
		}
		target := h.basePath + "/spaces/" + address + rest
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return r, true
	}
	rest, ok := strings.CutPrefix(escaped, "/spaces/"+address)
	if !ok || rest != "" && rest[0] != '/' {
		return r, false
	}
	inside, err := url.PathUnescape("/spaces/public" + rest)
	if err != nil {
		return r, false
	}
	clone := r.Clone(r.Context())
	clone.URL.Path, clone.URL.RawPath = inside, ""
	if escapedInside := "/spaces/public" + rest; escapedInside != clone.URL.EscapedPath() {
		clone.URL.RawPath = escapedInside
	}
	clone.RequestURI = clone.URL.RequestURI()
	return clone, false
}

// publicTitleForApps is the public space's name in an app's list of spaces:
// its configured title, or "Public space".
func (s *Service) publicTitleForApps() string {
	if t := s.config.Spaces["public"].Title; t != "" {
		return t
	}
	return "Public space"
}

// chooseUsername is ChooseUsername that also keeps the public space's
// address: a person at /spaces/demo/ would sit where the demo is.
func (s *Service) chooseUsername(ctx context.Context, id, value string) error {
	if a := s.publicAddressName(); a != "" && strings.EqualFold(strings.TrimSpace(value), a) {
		return invalid("That username is reserved. Please choose another.")
	}
	if normal, err := normalizeUsername(value); err == nil {
		if why := s.protectedUsername(normal); why != "" {
			return invalid(why)
		}
	}
	return s.accounts.store.ChooseUsername(ctx, id, value)
}
