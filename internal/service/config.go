package service

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Rates struct {
	WindowSeconds int `json:"windowSeconds"`
	ClientReads   int `json:"clientReads"`
	ClientWrites  int `json:"clientWrites"`
	SpaceReads    int `json:"spaceReads"`
	SpaceWrites   int `json:"spaceWrites"`
}

type Storage struct {
	MaxFileBytes        int64 `json:"maxFileBytes"`
	MaxRequestBytes     int64 `json:"maxRequestBytes"`
	MaxFiles            int   `json:"maxFiles"`
	MaxCurrentTextBytes int64 `json:"maxCurrentTextBytes"`
	MaxRepositoryBytes  int64 `json:"maxRepositoryBytes"`
}

type Limits struct {
	Rates   Rates   `json:"rates"`
	Storage Storage `json:"storage"`
}

type Global struct {
	Rates struct {
		WindowSeconds int `json:"windowSeconds"`
		Reads         int `json:"reads"`
		Writes        int `json:"writes"`
	} `json:"rates"`
	MaxQueuedWrites int `json:"maxQueuedWrites"`
	// MaxListWaiters bounds held HTTP long polls, independently of write workers.
	// Omitted or zero retains the historical 256-request default.
	MaxListWaiters int `json:"maxListWaiters,omitempty"`
	// SearchIndex turns on the search index (0.96.0, search_index.go).
	SearchIndex *searchIndexConfig `json:"searchIndex,omitempty"`
	// SQL turns on execute_sql with the DuckDB program (0.112.0,
	// data_sql.go).
	SQL *sqlConfig `json:"sql,omitempty"`
	// Export turns on exporting notes as Word, PDF and HTML with Pandoc
	// (0.143.0, export_note.go).
	Export *exportConfig `json:"export,omitempty"`
	// Clearance is what a request does that touches a space no door let
	// it into (0.146.0, clearance.go): "log" (default), "enforce" or "off".
	Clearance string `json:"clearance,omitempty"`
}

type SpaceConfig struct {
	Visibility string          `json:"visibility"`
	Overrides  json.RawMessage `json:"overrides"`
	// People are the usernames whose Metatrash Sync writes count as a
	// person's in this space, so they can lift its locks (see locks.go). A
	// configured space has no owner, and anyone may sign in to Sync on the
	// public space, so nobody else does.
	People []string `json:"people,omitempty"`
	// Reset puts the space back to a copy of an owned space on a schedule
	// (0.118.0, space_reset.go): a demo anyone may play in.
	Reset *SpaceReset `json:"reset,omitempty"`
	// Title and Address are the public space's name on its pages and the
	// address it is shown at, /spaces/<address>/ (0.149.0). Old
	// /spaces/public/ links then redirect there; agents and the site API
	// keep calling it "public". Only the public space takes them.
	Title   string `json:"title,omitempty"`
	Address string `json:"address,omitempty"`
	Limits  Limits `json:"-"`
}

type Config struct {
	ConfigVersion string                 `json:"configVersion"`
	Defaults      Limits                 `json:"defaults"`
	Global        Global                 `json:"global"`
	Spaces        map[string]SpaceConfig `json:"spaces"`
}

type Keys struct {
	ReadHashes  []string `json:"readHashes"`
	WriteHashes []string `json:"writeHashes"`
}

var spacePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)
var hashPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected one JSON value")
	}
	return nil
}

func validLimits(l Limits) bool {
	r, s := l.Rates, l.Storage
	return r.WindowSeconds > 0 && r.WindowSeconds <= 86400 && r.ClientReads > 0 && r.ClientWrites > 0 && r.SpaceReads > 0 && r.SpaceWrites > 0 && s.MaxFileBytes > 0 && s.MaxRequestBytes > 0 && s.MaxFiles > 0 && s.MaxCurrentTextBytes > 0 && s.MaxRepositoryBytes > 0
}

func loadConfig(path, keyPath string) (Config, map[string]Keys, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, nil, err
	}
	if err = strictJSON(b, &c); err != nil {
		return c, nil, err
	}
	if c.ConfigVersion != "0.1.0" || !validLimits(c.Defaults) || c.Global.Rates.WindowSeconds <= 0 || c.Global.Rates.WindowSeconds > 86400 || c.Global.Rates.Reads <= 0 || c.Global.Rates.Writes <= 0 || c.Global.MaxQueuedWrites <= 0 || c.Global.MaxQueuedWrites > 10000 {
		return c, nil, fmt.Errorf("invalid configuration version or limits")
	}
	if c.Global.MaxListWaiters, err = listWaiterLimit(c.Global.MaxListWaiters); err != nil {
		return c, nil, err
	}
	if si := c.Global.SearchIndex; si != nil {
		probe := *si
		if err = probe.check(string(filepath.Separator)); err != nil {
			return c, nil, err
		}
	}
	if sq := c.Global.SQL; sq != nil {
		probe := *sq
		if err = probe.check(); err != nil {
			return c, nil, err
		}
	}
	if ex := c.Global.Export; ex != nil {
		probe := *ex
		if err = probe.check(); err != nil {
			return c, nil, err
		}
	}
	switch c.Global.Clearance {
	case "", "log", "enforce", "off":
	default:
		return c, nil, fmt.Errorf("global.clearance must be \"log\", \"enforce\" or \"off\"")
	}
	keys := map[string]Keys{}
	if keyPath != "" {
		b, err = os.ReadFile(keyPath)
		if err != nil {
			return c, nil, err
		}
		if err = strictJSON(b, &keys); err != nil {
			return c, nil, err
		}
	}
	if c.Spaces["public"].Visibility != "public" {
		return c, nil, fmt.Errorf("public space is required")
	}
	for name, sc := range c.Spaces {
		if !spacePattern.MatchString(name) || (name != "public" && sc.Visibility != "private") {
			return c, nil, fmt.Errorf("invalid space configuration: %s", name)
		}
		if len(sc.People) > 50 {
			return c, nil, fmt.Errorf("invalid people: %s: at most 50 usernames", name)
		}
		for _, u := range sc.People {
			if len(u) > 32 || !usernamePattern.MatchString(u) {
				return c, nil, fmt.Errorf("invalid people: %s: %q is not a username", name, u)
			}
		}
		sc.Limits = c.Defaults
		if len(sc.Overrides) > 0 {
			// Reject null: it must not silently disable or preserve a setting.
			var raw any
			if err = json.Unmarshal(sc.Overrides, &raw); err != nil || containsNull(raw) {
				return c, nil, fmt.Errorf("invalid overrides: %s", name)
			}
			if err = strictJSON(sc.Overrides, &sc.Limits); err != nil {
				return c, nil, fmt.Errorf("invalid overrides: %s: %w", name, err)
			}
		}
		if !validLimits(sc.Limits) {
			return c, nil, fmt.Errorf("invalid limits: %s", name)
		}
		if err = checkPublicNaming(name, sc); err != nil {
			return c, nil, err
		}
		if sc.Reset != nil {
			if err = sc.Reset.check(); err != nil {
				return c, nil, fmt.Errorf("invalid reset: %s: %w", name, err)
			}
		}
		c.Spaces[name] = sc
		if sc.Visibility == "private" && len(keys[name].WriteHashes) == 0 {
			return c, nil, fmt.Errorf("private space %s needs a write key digest", name)
		}
	}
	for name, k := range keys {
		if c.Spaces[name].Visibility != "private" {
			return c, nil, fmt.Errorf("keys must belong to a configured private space")
		}
		for _, h := range append(append([]string{}, k.ReadHashes...), k.WriteHashes...) {
			if !digestPattern.MatchString(h) {
				return c, nil, fmt.Errorf("invalid SHA-256 key digest for %s", name)
			}
		}
	}
	return c, keys, nil
}

func containsNull(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case map[string]any:
		for _, value := range x {
			if containsNull(value) {
				return true
			}
		}
	case []any:
		for _, value := range x {
			if containsNull(value) {
				return true
			}
		}
	}
	return false
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// GenerateKey returns a bearer secret and its storage digest. Save only the digest server-side.
func GenerateKey() (string, string, error) {
	key, err := randomHex(32)
	if err != nil {
		return "", "", err
	}
	h := sha256.Sum256([]byte(key))
	return key, hex.EncodeToString(h[:]), nil
}

func matchesKey(key string, hashes []string) bool {
	h := sha256.Sum256([]byte(key))
	encoded := hex.EncodeToString(h[:])
	found := 0
	for _, candidate := range hashes {
		found |= subtle.ConstantTimeCompare([]byte(encoded), []byte(candidate))
	}
	return key != "" && found == 1
}

// checkPublicNaming checks a space's title and address (0.149.0): only the
// public space takes them; the title is one line, the address a free
// username's shape.
func checkPublicNaming(name string, sc SpaceConfig) error {
	if name != "public" && (sc.Title != "" || sc.Address != "") {
		return fmt.Errorf("invalid space configuration: %s: only the public space takes a title and an address", name)
	}
	if strings.ContainsAny(sc.Title, "<>\r\n") || len(sc.Title) > 80 || sc.Title != strings.TrimSpace(sc.Title) {
		return fmt.Errorf("invalid title: %s: one line of at most 80 bytes", name)
	}
	if sc.Address != "" {
		if _, err := normalizeUsername(sc.Address); err != nil || sc.Address != strings.ToLower(sc.Address) {
			return fmt.Errorf("invalid address: %s: 3 to 32 lowercase letters or numbers with single hyphens, not a reserved name", name)
		}
	}
	return nil
}
