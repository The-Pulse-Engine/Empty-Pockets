package finding

import (
	"strings"
	"testing"
)

func TestClip(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                   "plain",
		"two\nlines\t":            "two lines",
		"red \x1b[31m":            "red ?[31m",
		"turn \u202e around":      "turn ? around",
		"bad \xff byte":           "bad ? byte",
		"नमस्ते":                  "नमस्ते",
		strings.Repeat("a", 1000): strings.Repeat("a", 200) + "...",
	} {
		if got := Clip(in); got != want {
			t.Errorf("Clip(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrintablePath(t *testing.T) {
	dir := strings.Repeat("long/", 50)
	if got := PrintablePath(dir + "a\nb\x1b\u202e.jpg"); got != dir+"a b??.jpg" {
		t.Errorf("unexpected path %q", got)
	}
}
