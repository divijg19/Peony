package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBuildEditorCommandKeepsQuotedPathAndArguments(t *testing.T) {
	editor := filepath.Join(t.TempDir(), "example editor")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	command, err := buildEditorCommand(`"`+editor+`" --title "Tend this thought" '' '$HOME'`, "draft file")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{editor, "--title", "Tend this thought", "", "$HOME", "draft file"}
	if !reflect.DeepEqual(command.Args, want) {
		t.Fatalf("arguments = %q, want %q", command.Args, want)
	}
	if _, err := buildEditorCommand(`"unterminated`, "draft"); err == nil {
		t.Fatal("accepted malformed editor command")
	}
}

func TestParseTendDraftPreservesThoughtAndNote(t *testing.T) {
	const separator = "--- optional note: draft marker ---"
	const thought = "// keep this\n--- note ---\n内容"
	const note = "a note\n--- content ---"
	content, parsedNote, err := parseEditorTemplate(thought+"\n\n"+separator+"\n"+note, separator)
	if err != nil {
		t.Fatal(err)
	}
	if *content != thought || parsedNote == nil || *parsedNote != note {
		t.Fatalf("parsed thought = %q, note = %v; want %q and %q", *content, parsedNote, thought, note)
	}
}

func TestParseTendDraftRequiresOneSeparatorAndNonemptyContent(t *testing.T) {
	const separator = "--- optional note: draft marker ---"
	for name, input := range map[string]string{
		"missing separator":   "ordinary thought\n--- note ---\nordinary text",
		"duplicate separator": "thought\n" + separator + "\nnote\n" + separator,
		"empty thought":       "\n" + separator + "\nnotes only",
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := parseEditorTemplate(input, separator); err == nil {
				t.Fatal("invalid draft was accepted")
			}
		})
	}
	thought, note, err := parseEditorTemplate("thought\r\n"+separator+"\r\n", separator)
	if err != nil || thought == nil || *thought != "thought" || note != nil {
		t.Fatalf("CRLF draft with blank note: thought=%v note=%v err=%v", thought, note, err)
	}
}
