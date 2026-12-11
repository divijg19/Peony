package cli

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/divijg19/peony/internal/config"
	"github.com/divijg19/peony/internal/textutil"
)

func buildEditorCommand(editor string, path string) (*exec.Cmd, error) {
	argv, err := textutil.SplitCommand(editor)
	if err != nil {
		return nil, err
	}
	if len(argv) == 0 {
		return nil, fmt.Errorf("empty editor")
	}

	editorBin, err := exec.LookPath(argv[0])
	if err != nil {
		return nil, err
	}

	args := argv[1:]
	base := filepath.Base(editorBin)
	if base == "code" || base == "code-insiders" || base == "codium" || base == "vscodium" {
		hasWait := false
		for _, a := range args {
			if a == "--wait" {
				hasWait = true
				break
			}
		}
		if !hasWait {
			args = append(args, "--wait")
		}
	}

	args = append(args, path)
	return exec.Command(editorBin, args...), nil
}

func availableEditors() []string {
	candidates := []string{os.Getenv("VISUAL"), os.Getenv("EDITOR"), "code", "code-insiders", "codium", "vscodium", "subl", "sublime", "nvim", "vim", "vi", "nano", "emacs", "micro", "kate", "gedit"}
	seen := make(map[string]struct{})
	editors := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if _, ok := seen[candidate]; ok {
			continue
		}
		argv, err := textutil.SplitCommand(candidate)
		if err != nil || len(argv) == 0 {
			continue
		}
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		seen[candidate] = struct{}{}
		editors = append(editors, candidate)
	}

	return editors
}

// openTendDraft returns the draft path once its contents are written, even if
// the editor exits with an error or the edited draft cannot be parsed.
func openTendDraft(initialContent string) (path string, content *string, note *string, err error) {
	file, err := os.CreateTemp("", "peony-tend-*.txt")
	if err != nil {
		return "", nil, nil, err
	}
	separator := "--- optional note (leave this line in place): " + rand.Text() + " ---"

	_, err = file.WriteString(initialContent + "\n\n" + separator + "\n")
	closeErr := file.Close()
	if err != nil {
		_ = os.Remove(file.Name())
		return "", nil, nil, err
	}
	if closeErr != nil {
		_ = os.Remove(file.Name())
		return "", nil, nil, closeErr
	}
	path = file.Name()

	var cmd *exec.Cmd
	if cfg, _ := config.Load(); strings.TrimSpace(cfg.Editor) != "" {
		configured := strings.TrimSpace(cfg.Editor)
		cmd, err = buildEditorCommand(configured, path)
		if err != nil {
			_ = os.Remove(path)
			return "", nil, nil, fmt.Errorf("configured editor: %w", err)
		}
	} else {
		editors := []string{os.Getenv("VISUAL"), os.Getenv("EDITOR"), "nano", "vim", "vi"}
		for _, e := range editors {
			cmd, err = buildEditorCommand(e, path)
			if err == nil {
				break
			}
			cmd = nil
		}
		if cmd == nil {
			_ = os.Remove(path)
			return "", nil, nil, fmt.Errorf("no editor found in $VISUAL/$EDITOR and no fallback (nano/vim/vi) is available")
		}
	}

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err = cmd.Run()
	if err != nil {
		return path, nil, nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return path, nil, nil, err
	}
	content, note, err = parseEditorTemplate(string(data), separator)
	return path, content, note, err
}

func parseEditorTemplate(text, separator string) (*string, *string, error) {
	lines := strings.Split(text, "\n")
	boundary := -1
	for index, line := range lines {
		if strings.TrimSuffix(line, "\r") == separator {
			if boundary >= 0 {
				return nil, nil, fmt.Errorf("draft contains more than one note separator")
			}
			boundary = index
		}
	}
	if boundary < 0 {
		return nil, nil, fmt.Errorf("draft note separator is missing")
	}

	contentText := strings.TrimSpace(strings.Join(lines[:boundary], "\n"))
	if contentText == "" {
		return nil, nil, fmt.Errorf("edited content is empty")
	}

	noteText := strings.TrimSpace(strings.Join(lines[boundary+1:], "\n"))
	var note *string
	if noteText != "" {
		note = &noteText
	}
	return &contentText, note, nil
}
