// Package finding describes one piece of hidden data in a file.
package finding

import (
	"strings"
	"unicode"
)

// Group says what kind of thing the data tells about a person.
type Group string

const (
	Location Group = "location"
	Identity Group = "identity"
	Time     Group = "time"
	Device   Group = "device"
	History  Group = "history"
	Hidden   Group = "hidden"
)

type Risk string

const (
	High   Risk = "high"
	Medium Risk = "medium"
	Low    Risk = "low"
)

// Action says what the clean step does with the data.
type Action string

const (
	Remove Action = "remove"
	Keep   Action = "keep"
)

// Finding is one item in the report. The plain-word text for ID is in internal/messages.
type Finding struct {
	ID     string `json:"id"` // stable, for example "jpeg.exif.gps"
	Group  Group  `json:"group"`
	Risk   Risk   `json:"risk"`
	Value  string `json:"value,omitempty"` // private data: show it in the report, never in an error or a log
	Where  string `json:"where"`
	Action Action `json:"action"`
	Reason string `json:"reason,omitempty"` // why a kept item stays; the engine fills it from internal/messages
}

// maxValue keeps one long comment from filling the screen.
const maxValue = 200

// Clip makes text from a file safe to print: one line, limited length, and no characters
// that can control a terminal or change the reading direction.
func Clip(s string) string {
	return strings.TrimSpace(printable(s, maxValue))
}

// PrintablePath replaces terminal controls without cutting off the file name.
func PrintablePath(s string) string {
	return printable(s, 0)
}

func printable(s string, limit int) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.ToValidUTF8(s, "?") {
		if limit > 0 && n == limit {
			b.WriteString("...")
			break
		}
		switch {
		case unicode.IsSpace(r):
			r = ' '
		case !unicode.IsPrint(r):
			r = '?'
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// Leaks reports whether the clean step still has something to remove.
func Leaks(fs []Finding) bool {
	for _, f := range fs {
		if f.Action == Remove {
			return true
		}
	}
	return false
}
