package main

import "os"

// markFromInternet adds Windows' Mark of the Web (the Zone.Identifier
// stream, zone 3 = internet) to a downloaded file. Not every disk keeps
// alternate streams (FAT, some network drives): then there is nothing to do.
func markFromInternet(full string) {
	_ = os.WriteFile(full+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0644)
}
