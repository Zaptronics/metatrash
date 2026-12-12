package main

import "testing"

func TestProgramsStayOnlineOnly(t *testing.T) {
	server, _ := testSpace(t)
	h := newHarness(t, server, "writer", t.TempDir())
	h.agentWrite("tools/setup.exe.", "MZ not really\n")
	h.agentWrite("tools/invoice.lnk", "shortcut\n")
	h.agentWrite("tools/build.ps1", "Write-Host hi\n")
	h.sync()
	for _, name := range []string{"tools/invoice.lnk", "tools/setup.exe."} {
		if _, ok := h.localText(name); ok {
			t.Fatalf("%s was downloaded", name)
		}
	}
	if text, _ := h.localText("tools/build.ps1"); text != "Write-Host hi\n" {
		t.Fatal("a script was not downloaded")
	}
	// Your own program is still uploaded, and a change in the space never replaces it.
	h.put("mine.bat.lnk", "mine\n")
	h.sync()
	if h.remoteText("mine.bat.lnk") != "mine\n" {
		t.Fatal("local program not uploaded")
	}
	h.agentWrite("mine.bat.lnk", "theirs\n")
	h.sync()
	if text, _ := h.localText("mine.bat.lnk"); text != "mine\n" {
		t.Fatalf("space's program replaced the local one: %q", text)
	}
	// A deletion in the space still removes the local copy.
	state, _ := h.remote()
	if _, err := h.agent.remove(h.ctx, "mine.bat.lnk", state); err != nil {
		t.Fatal(err)
	}
	h.sync()
	if _, ok := h.localText("mine.bat.lnk"); ok {
		t.Fatal("deleted program left behind")
	}
}

func TestFileTypes(t *testing.T) {
	for name, want := range map[string]bool{"a/setup.EXE": true, "x.lnk ": true, "x.url.": true, "notes.md": false, "exe": false, ".exe": false, "build.ps1": false} {
		if got := keptOnlineOnly(name); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
	if !needsInternetMark("b/Run.CMD") || needsInternetMark("a.txt") {
		t.Error("internet mark types")
	}
}
