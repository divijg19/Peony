// Package textutil provides small terminal-text helpers shared by the CLI and Bloom.
package textutil

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Collapse trims s and collapses runs of whitespace into single spaces.
func Collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Truncate shortens s to width terminal cells, preserving ANSI sequences and wide characters.
func Truncate(s string, width int, tail string) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(tail) >= width {
		tail = ""
	}
	return ansi.Truncate(s, width, tail)
}

// OneLine collapses whitespace and truncates with an ASCII ellipsis.
func OneLine(s string, width int) string {
	return Truncate(Collapse(s), width, "...")
}

// Overview collapses whitespace and truncates with a single-character ellipsis.
func Overview(s string, width int) string {
	return Truncate(Collapse(s), width, "…")
}
