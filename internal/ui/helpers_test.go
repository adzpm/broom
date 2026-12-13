package ui

import "github.com/charmbracelet/x/ansi"

// stripANSI removes styling so a test reads what a terminal without
// colors would show.
func stripANSI(s string) string { return ansi.Strip(s) }
