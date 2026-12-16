package nodeview

import (
	"fmt"
	"strings"
	"time"
)

// fmtTime formats a time: only the time of day today, with the date on other days
func fmtTime(t time.Time) string {
	return fmtTimeAt(t, time.Now())
}

// fmtTimeAt is fmtTime at the time now
func fmtTimeAt(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04:05") // Only time
	}
	return t.Format("2006-01-02 15:04:05") // Full date and time
}

// FormatDuration formats a duration: "01:32", "24:00:00", milliseconds below a second
func FormatDuration(d time.Duration) string {
	if d < time.Second {
		d = d.Round(time.Millisecond)
		return d.String()
	}

	d = d.Round(time.Second)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second

	if h > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
	} else {
		return fmt.Sprintf("%02d:%02d", m, s)
	}
}

// shellEscape escapes a single argument for safe use in a shell command.
func shellEscape(arg string) string {
	// If the argument is empty or contains special characters, wrap it in single quotes
	if arg == "" || strings.ContainsAny(arg, " \t\n\"'\\$`!&|<>*?[]{}()") {
		// Escape single quotes by closing the quote, inserting an escaped quote, and reopening
		arg = strings.ReplaceAll(arg, "'", "'\"'\"'")
		return "'" + arg + "'"
	}
	return arg
}

// buildCommandLine takes a slice of arguments and returns a shell-safe command line string.
func buildCommandLine(args []string) string {
	if len(args) == 0 {
		return ""
	}

	escaped := make([]string, len(args))
	for i, arg := range args {
		escaped[i] = shellEscape(arg)
	}
	return strings.Join(escaped, " ")
}
