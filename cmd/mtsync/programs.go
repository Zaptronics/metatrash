package main

import (
	"path"
	"strings"
)

// Security sweep 2026-12-10 (audit 2026-12-03 F-06): anyone who can write
// to a space could put a program there, and mtsync would drop it into the
// synced folder where a double-click runs it. Files of these types stay
// online only: mtsync never downloads them from the space (a local one is
// still uploaded, and a deletion in the space still removes the local copy).
var keptOnline = map[string]bool{}

// Scripts and macro documents developers and offices really sync are
// downloaded, but on Windows marked as coming from the internet (Mark of
// the Web), so Windows, PowerShell and Office treat them as untrusted.
var markedFromInternet = map[string]bool{}

func init() {
	for _, ext := range strings.Fields(`exe com scr pif cpl msi msp mst msix msixbundle appx appxbundle
		appinstaller application appref-ms gadget lnk url website scf hta jar jnlp
		settingcontent-ms library-ms searchconnector-ms msc diagcab wsb vbs vbe wsf wsh wsc sct jse
		chm reg inf iso img vhd vhdx dmg pkg app command tool terminal webloc inetloc fileloc
		desktop workflow appimage`) {
		keptOnline[ext] = true
	}
	for _, ext := range strings.Fields(`bat cmd ps1 psm1 psd1 ps1xml js mjs cjs py pyw sh bash
		docm dotm xlsm xltm xlam pptm potm ppam xll`) {
		markedFromInternet[ext] = true
	}
}

// fileType is path's extension in lower case, ignoring the trailing dots and
// spaces Windows drops from names.
func fileType(p string) string {
	name := strings.ToLower(strings.TrimRight(path.Base(p), ". "))
	at := strings.LastIndexByte(name, '.')
	if at <= 0 {
		return ""
	}
	return name[at+1:]
}

func keptOnlineOnly(p string) bool { return keptOnline[fileType(p)] }

func needsInternetMark(p string) bool { return markedFromInternet[fileType(p)] }
