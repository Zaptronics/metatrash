package service

import "testing"

// The write gate hears when a change touches a folder's settings (0.136.0),
// so an extension can let someone change files but not locks or access.
func TestChangesSettings(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	for _, c := range []struct {
		changes []commitChange
		want    bool
	}{
		{[]commitChange{{id, "write", "notes/plan.md"}}, false},
		{[]commitChange{{id, "create", "notes/.mt.json"}, {id, "create", "notes/AGENTS.md"}}, false},
		{[]commitChange{{id, "write", "notes/.mt.json"}}, true},
		{[]commitChange{{id, "write", ".metatrash.json"}}, true},
		{[]commitChange{{id, "write", "a.md"}, {id, "delete", "old/.mt.json"}}, true},
		{[]commitChange{{id, "move", "x/.mt.json"}}, true},
		{[]commitChange{{id, "write", "notes/not.mt.json"}}, false},
	} {
		if got := changesSettings(c.changes); got != c.want {
			t.Errorf("%v: %v", c.changes, got)
		}
	}
}
