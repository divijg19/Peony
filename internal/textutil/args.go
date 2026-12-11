package textutil

import (
	"errors"
	"strings"
	"unicode"
)

// SplitCommand splits a command into literal arguments. Quotes and backslashes
// group arguments; shell expansions and operators are never evaluated.
func SplitCommand(command string) ([]string, error) {
	var args []string
	var word strings.Builder
	var quote rune
	var escaped, started bool
	for _, char := range command {
		switch {
		case escaped:
			if quote == '"' && char != '"' && char != '\\' {
				word.WriteRune('\\')
			}
			word.WriteRune(char)
			escaped = false
		case quote != 0:
			if char == quote {
				quote = 0
			} else if char == '\\' && quote == '"' {
				escaped = true
			} else {
				word.WriteRune(char)
			}
		case char == '\\':
			escaped = true
			started = true
		case char == '\'' || char == '"':
			quote = char
			started = true
		case unicode.IsSpace(char):
			if started {
				args = append(args, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(char)
			started = true
		}
	}
	if escaped || quote != 0 {
		return nil, errors.New("incomplete quote or escape in command")
	}
	if started {
		args = append(args, word.String())
	}
	return args, nil
}
