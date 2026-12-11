package textutil

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestCollapse(t *testing.T) {
	if got := Collapse("  hello \n\t world  "); got != "hello world" {
		t.Fatalf("Collapse() = %q, want %q", got, "hello world")
	}
}

func TestTruncateKeepsUTF8AndWideCharacters(t *testing.T) {
	for _, input := range []string{"hello", "ééééé", "日本語の文章", "🌸🌸🌸🌸"} {
		got := Truncate(input, 5, "…")
		if !utf8.ValidString(got) {
			t.Fatalf("Truncate(%q) produced invalid UTF-8: %q", input, got)
		}
		if width := ansi.StringWidth(got); width > 5 {
			t.Fatalf("Truncate(%q) width = %d, want <= 5: %q", input, width, got)
		}
	}
}

func TestTruncatePreservesANSISequences(t *testing.T) {
	input := "\x1b[31mhello world\x1b[0m"
	got := Truncate(input, 8, "...")
	if !utf8.ValidString(got) {
		t.Fatalf("Truncate() produced invalid UTF-8: %q", got)
	}
	if width := ansi.StringWidth(got); width > 8 {
		t.Fatalf("width = %d, want <= 8: %q", width, got)
	}
	if !strings.HasPrefix(got, "\x1b[31mhello") {
		t.Fatalf("ANSI prefix was not preserved: %q", got)
	}
}

func TestOneLineAndOverview(t *testing.T) {
	if got := OneLine("  one\n two ", 20); got != "one two" {
		t.Fatalf("OneLine() = %q, want %q", got, "one two")
	}
	if got := Overview("abcdefgh", 5); got != "abcd…" {
		t.Fatalf("Overview() = %q, want %q", got, "abcd…")
	}
}
