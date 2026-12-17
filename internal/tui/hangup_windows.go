package tui

// terminalClosed is always false on Windows: a closed console window ends its programs itself
func terminalClosed(uintptr) bool { return false }
