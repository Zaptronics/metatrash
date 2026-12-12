//go:build !windows

package main

// markFromInternet: only Windows has Mark of the Web; macOS quarantine is
// for apps, which mtsync keeps online only.
func markFromInternet(string) {}
