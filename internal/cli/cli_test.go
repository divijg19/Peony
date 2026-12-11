package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolatePeony(t *testing.T) {
	t.Helper()
	t.Setenv("PEONY_DB_PATH", filepath.Join(t.TempDir(), "peony.db"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func TestVersionUsesLowercaseInvocation(t *testing.T) {
	isolatePeony(t)

	for _, args := range [][]string{{"version"}, {"VERSION"}, {"-v"}, {"--version"}} {
		output := captureStdout(t, func() {
			if code := Run(args); code != 0 {
				t.Fatalf("Run(%v) exit code = %d, want 0", args, code)
			}
		})
		if !strings.HasPrefix(output, "peony ") {
			t.Fatalf("Run(%v) output = %q, want lowercase peony invocation", args, output)
		}
		if strings.HasPrefix(output, "Peony ") {
			t.Fatalf("Run(%v) output = %q, must not use Peony as the invocation", args, output)
		}
	}
}

func TestHelpUsesLowercaseInvocation(t *testing.T) {
	isolatePeony(t)

	output := captureStdout(t, func() {
		if code := Run([]string{"--help"}); code != 0 {
			t.Fatalf("--help exit code = %d, want 0", code)
		}
	})
	if !strings.HasPrefix(output, "peony:") || !strings.Contains(output, "peony <command>") {
		t.Fatalf("help output missing lowercase invocation: %q", output)
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Peony ") {
			t.Fatalf("help line uses Peony as an invocation: %q", line)
		}
	}

	if code := Run([]string{"help", "VIEW"}); code != 0 {
		t.Fatalf("help VIEW exit code = %d, want 0", code)
	}
}

func TestInvalidArgumentCountsReturnUsageError(t *testing.T) {
	isolatePeony(t)

	for _, args := range [][]string{
		{"view", "a", "b"},
		{"tend", "1", "2"},
		{"evolve", "1", "2"},
	} {
		if code := Run(args); code != 2 {
			t.Fatalf("Run(%v) exit code = %d, want 2", args, code)
		}
	}
	if _, err := os.Stat(os.Getenv("PEONY_DB_PATH")); !os.IsNotExist(err) {
		t.Fatalf("invalid arguments opened the database: %v", err)
	}
	if code := Run([]string{"config"}); code != 0 {
		t.Fatalf("config exit = %d", code)
	}
	if _, err := os.Stat(os.Getenv("PEONY_DB_PATH")); !os.IsNotExist(err) {
		t.Fatalf("config opened the database: %v", err)
	}
}

func TestAddCapturesAllPipedInput(t *testing.T) {
	isolatePeony(t)
	const thought = "first line\n\n次の行"
	input, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if _, err := io.WriteString(writer, thought); err != nil {
		writer.Close()
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	previous := os.Stdin
	os.Stdin = input
	t.Cleanup(func() { os.Stdin = previous })

	output := captureStdout(t, func() {
		if code := Run([]string{"ADD"}); code != 0 {
			t.Fatalf("add exit code = %d", code)
		}
	})
	if output != "Saved as #1\n" {
		t.Fatalf("piped add output = %q", output)
	}
	st, closeDB, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	got, _, err := st.GetThought(1)
	if err != nil || got.Content != thought {
		t.Fatalf("captured content = %q, err = %v; want %q", got.Content, err, thought)
	}
}

func TestRunTUILaunchesRunner(t *testing.T) {
	previous := TUIRunner
	defer func() {
		TUIRunner = previous
	}()

	called := 0
	TUIRunner = func() int {
		called++
		return 7
	}

	if code := Run([]string{"tui"}); code != 7 {
		t.Fatalf("exit code = %d, want 7", code)
	}
	if called != 1 {
		t.Fatalf("runner calls = %d, want 1", called)
	}
}

func TestRunTUIRejectsArgsWithoutLaunchingRunner(t *testing.T) {
	previous := TUIRunner
	defer func() {
		TUIRunner = previous
	}()

	called := 0
	TUIRunner = func() int {
		called++
		return 0
	}

	code := Run([]string{"tui", "--later"})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if called != 0 {
		t.Fatalf("runner calls = %d, want 0", called)
	}
}

func TestRunHelpTUI(t *testing.T) {
	output := captureStdout(t, func() {
		if code := Run([]string{"help", "tui"}); code != 0 {
			t.Fatalf("help tui exit code = %d, want 0", code)
		}
	})
	if !strings.Contains(output, "peony tui") || !strings.Contains(output, "bloom") {
		t.Fatalf("unexpected tui help output: %q", output)
	}
}

func TestRunBloomIsNotACommand(t *testing.T) {
	previous := TUIRunner
	defer func() {
		TUIRunner = previous
	}()

	called := 0
	TUIRunner = func() int {
		called++
		return 0
	}

	code := Run([]string{"bloom"})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if called != 0 {
		t.Fatalf("runner calls = %d, want 0", called)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	oldStdout := os.Stdout
	readEnd, writeEnd, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writeEnd
	defer func() {
		os.Stdout = oldStdout
	}()

	fn()

	if err := writeEnd.Close(); err != nil {
		t.Fatalf("close write end: %v", err)
	}

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, readEnd); err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	return buf.String()
}
