package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/divijg19/peony/internal/config"
	"github.com/divijg19/peony/internal/core"
	"github.com/divijg19/peony/internal/storage"
	"github.com/divijg19/peony/internal/textutil"
	"github.com/divijg19/peony/internal/tui"
	"github.com/divijg19/peony/internal/version"
)

// PrintHelp prints the CLI usage and examples.
func PrintHelp() {
	fmt.Print(`peony: a calm holding space for unfinished thoughts

Usage:
  peony <command> [args]

Commands:
  help, h, -h, --help       Show this help or detailed help for a command
  version, -v, --version    Show version
  add, a                   Capture a thought
  view, v                  View the list of thoughts or a thought by id
  tend, t                  List thoughts which are ready to be tended
  release, r               Permanently release a thought
  evolve, e                Mark a thought as evolved
  config, c                View and edit defaults for Peony
  tui                      Open Bloom, the Peony terminal garden

Syntax:
  peony add [content]
  peony view [id|filter]
  peony tend [id]
  peony release <id>
  peony evolve [id]
  peony config [setting]
  peony tui

Examples:
  peony help view
  peony add "I want to build a log cabin"
  peony view 12
  peony view --archived
  peony tui
  bloom  (if installed as an optional shell alias)

The command name is always lowercase: peony

For detailed help on a command:
  peony help <command>
`)
}

// openStore opens the configured SQLite-backed store and returns a close function.
func openStore() (*storage.Store, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	st, closeDB, err := storage.OpenDefault()
	if err != nil {
		return nil, nil, err
	}
	st.SetSettleDuration(config.SettleDuration(cfg))
	return st, closeDB, nil
}

func printReadyNotice(st *storage.Store) {
	n, err := st.CountTendReady()
	if err == nil && st.DidCountTendChange(n) && n > 0 {
		fmt.Fprintf(os.Stderr, "🌱 %d thoughts feel ready for tending. Run: peony tend\n", n)
	}
}

// cmdAdd captures a thought and appends the initial captured event.
func cmdAdd(args []string) int {
	content := strings.TrimSpace(strings.Join(args, " "))
	if len(args) == 0 {
		var input string
		var err error
		if term.IsTerminal(os.Stdin.Fd()) {
			fmt.Print("What would you like to hold? ")
			input, err = bufio.NewReader(os.Stdin).ReadString('\n')
		} else {
			var data []byte
			data, err = io.ReadAll(os.Stdin)
			input = string(data)
		}
		if err != nil && !errors.Is(err, io.EOF) {
			fmt.Fprintf(os.Stderr, "add: read: %v\n", err)
			return 1
		}
		content = strings.TrimSpace(input)
	}

	if content == "" {
		fmt.Fprintln(os.Stderr, "add: content is empty")
		return 1
	}

	st, closeDB, err := openStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "add: %v\n", err)
		return 1
	}
	defer closeDB()

	id, err := st.CaptureThought(content)
	if err != nil {
		fmt.Fprintf(os.Stderr, "add: %v\n", err)
		return 1
	}

	fmt.Printf("Saved as #%d\n", id)
	return 0
}

// cmdView shows a paginated list of thoughts or a single thought with its event history.
func cmdView(args []string) int {
	if len(args) == 0 {
		st, closeDB, err := openStore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "view: %v\n", err)
			return 1
		}
		defer closeDB()

		printReadyNotice(st)
		return paginateThoughts(bufio.NewReader(os.Stdin), 10, 80, st.ListThoughtsByPagination)
	}
	if len(args) == 1 {
		if id, err := strconv.ParseInt(args[0], 10, 64); err == nil && id > 0 {
			st, closeDB, err := openStore()
			if err != nil {
				fmt.Fprintf(os.Stderr, "view: %v\n", err)
				return 1
			}
			defer closeDB()

			thought, events, err := st.GetThought(id)
			if err != nil {
				fmt.Fprintf(os.Stderr, "view: %v\n", err)
				return 1
			}

			printReadyNotice(st)
			fmt.Printf("#%d  %s  (tends: %d)\n", thought.ID, thought.CurrentState, thought.TendCounter)

			now := time.Now().UTC()

			formatShortUTC := func(t time.Time) string {
				return t.UTC().Format("2006-01-02 15:04Z")
			}

			formatRelative := func(t time.Time, now time.Time) string {
				d := t.Sub(now)
				if d < 0 {
					d = -d
					switch {
					case d < time.Minute:
						return "just now"
					case d < time.Hour:
						return fmt.Sprintf("%dm ago", int(d.Minutes()))
					case d < 24*time.Hour:
						return fmt.Sprintf("%dh ago", int(d.Hours()))
					default:
						return fmt.Sprintf("%dd ago", int(d.Hours()/24))
					}
				}

				switch {
				case d < time.Minute:
					return "in <1m"
				case d < time.Hour:
					return fmt.Sprintf("in %dm", int(d.Minutes()))
				case d < 24*time.Hour:
					return fmt.Sprintf("in %dh", int(d.Hours()))
				default:
					return fmt.Sprintf("in %dd", int(d.Hours()/24))
				}
			}

			switch thought.CurrentState {
			case core.StateCaptured, core.StateResting:
				eligible := core.EligibleToSurface(thought, now)
				if eligible {
					fmt.Println("Eligible: yes")
				} else {
					fmt.Printf("Eligible: %s (at %s)\n", formatRelative(thought.EligibilityAt, now), formatShortUTC(thought.EligibilityAt))
				}
			case core.StateTended:
				fmt.Println("Needs resolution: rest/evolve/release/archive")
			case core.StateEvolved, core.StateArchived:
				fmt.Printf("Terminal: %s\n", thought.CurrentState)
			default:
				fmt.Printf("State: %s\n", thought.CurrentState)
			}

			fmt.Println()
			fmt.Println("CONTENT")
			fmt.Println(thought.Content)

			fmt.Println()
			fmt.Println("META")
			fmt.Printf("Created:  %s (%s)\n", formatShortUTC(thought.CreatedAt), formatRelative(thought.CreatedAt, now))
			fmt.Printf("Updated:  %s (%s)\n", formatShortUTC(thought.UpdatedAt), formatRelative(thought.UpdatedAt, now))
			fmt.Printf("Eligible: %s (%s)\n", formatShortUTC(thought.EligibilityAt), formatRelative(thought.EligibilityAt, now))

			if thought.LastTendedAt != nil {
				fmt.Printf("Last tended: %s (%s)\n", formatShortUTC(*thought.LastTendedAt), formatRelative(*thought.LastTendedAt, now))
			}
			if thought.Valence != nil {
				fmt.Printf("Valence: %d\n", *thought.Valence)
			}
			if thought.Energy != nil {
				fmt.Printf("Energy: %d\n", *thought.Energy)
			}

			if len(events) > 0 {
				fmt.Println()
				fmt.Println("EVENTS")
				for _, ev := range events {
					at := formatShortUTC(ev.At)

					transition := ""
					if ev.PreviousState != nil || ev.NextState != nil {
						prevState := ""
						nextState := ""
						if ev.PreviousState != nil {
							prevState = string(*ev.PreviousState)
						}
						if ev.NextState != nil {
							nextState = string(*ev.NextState)
						}

						if prevState == "" && nextState != "" {
							transition = " " + nextState
						} else if prevState != "" && nextState == "" {
							transition = " " + prevState
						} else if prevState != "" || nextState != "" {
							transition = fmt.Sprintf(" %s → %s", prevState, nextState)
						}
					}

					fmt.Printf("- %s  %s%s\n", at, ev.Kind, transition)
					if ev.Note != nil && strings.TrimSpace(*ev.Note) != "" {
						fmt.Printf("  note: %s\n", strings.TrimSpace(*ev.Note))
					}
				}
			}
			return 0
		}
		filter := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(args[0]), "--"))

		state, ok := core.ParseState(filter)
		if !ok {
			fmt.Fprintln(os.Stderr, "view: invalid filter")
			return 2
		}
		st, closeDB, err := openStore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "view: %v\n", err)
			return 1
		}
		defer closeDB()

		printReadyNotice(st)
		return paginateThoughts(bufio.NewReader(os.Stdin), 10, 80, func(limit, offset int) ([]core.Thought, error) {
			return st.FilterViewByPagination(limit, offset, state)
		})
	}
	fmt.Fprintln(os.Stderr, "view: usage: `peony view [id|filter]`")
	return 2
}

// paginateThoughts renders a page of thoughts and lets the reader move through them.
// It requests one row beyond the page size so the last page does not bounce.
func paginateThoughts(reader *bufio.Reader, pageSize, overviewWidth int, fetch func(limit, offset int) ([]core.Thought, error)) int {
	page := 0
	for {
		thoughts, err := fetch(pageSize+1, page*pageSize)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		hasNext := len(thoughts) > pageSize
		if hasNext {
			thoughts = thoughts[:pageSize]
		}

		if len(thoughts) == 0 {
			if page == 0 {
				fmt.Println("No thoughts to show yet.")
				return 0
			}
			page--
			continue
		}

		fmt.Printf("Page %d\n", page+1)
		fmt.Printf("%-6s %-10s %-5s %-20s %s\n", "ID", "STATE", "TEND", "UPDATED", "OVERVIEW")
		for _, th := range thoughts {
			fmt.Printf("%-6d %-10s %-5d %-20s %s\n",
				th.ID,
				th.CurrentState,
				th.TendCounter,
				th.UpdatedAt.UTC().Format("2006-01-02 15:04"),
				textutil.Overview(th.Content, overviewWidth),
			)
		}

		fmt.Print("[n]ext, [p]rev, [q]uit: ")
		line, err := reader.ReadString('\n')
		if errors.Is(err, io.EOF) && line == "" {
			return 0
		}
		if err != nil && !errors.Is(err, io.EOF) {
			fmt.Fprintf(os.Stderr, "read page command: %v\n", err)
			return 1
		}

		switch strings.ToLower(strings.TrimSpace(line)) {
		case "q":
			return 0
		case "p":
			if page > 0 {
				page--
			}
		default:
			if hasNext {
				page++
			}
		}
	}
}

// cmdTend lists eligible thoughts or runs the interactive tend flow for a specific thought ID.
func cmdTend(args []string) int {
	if len(args) == 0 {
		st, closeDB, err := openStore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "tend: %v\n", err)
			return 1
		}
		defer closeDB()

		return paginateThoughts(bufio.NewReader(os.Stdin), 10, 60, st.ListTendThoughtsByPagination)
	}

	if len(args) == 1 {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			fmt.Fprintln(os.Stderr, "tend: invalid id")
			return 2
		}

		st, closeDB, err := openStore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "tend: %v\n", err)
			return 1
		}
		defer closeDB()

		thought, err := st.GetTendThought(id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tend: %v\n", err)
			return 1
		}

		reader := bufio.NewReader(os.Stdin)

		draftPath, editedContent, editedNote, err := openTendDraft(thought.Content)
		draftHandled := false
		if draftPath != "" {
			defer func() {
				if draftHandled {
					_ = os.Remove(draftPath)
				} else {
					fmt.Fprintf(os.Stderr, "tend: draft kept at %s\n", draftPath)
				}
			}()
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "tend: edit: %v\n", err)
			return 1
		}
		if editedContent == nil {
			fmt.Fprintln(os.Stderr, "tend: edited content is empty")
			return 1
		}

		ok, err := promptYesNo(reader, "Are you satisfied with the changes?")
		if err != nil {
			fmt.Fprintf(os.Stderr, "tend: %v\n", err)
			return 1
		}
		if !ok {
			draftHandled = true
			return 0
		}

		mark, err := promptYesNo(reader, "Do you want to mark this thought as tended? (Your note will be saved only if you say yes.)")
		if err != nil {
			fmt.Fprintf(os.Stderr, "tend: %v\n", err)
			return 1
		}

		if !mark {
			if err := st.UpdateThoughtContent(thought, *editedContent); err != nil {
				fmt.Fprintf(os.Stderr, "tend: save: %v\n", err)
				return 1
			}
			draftHandled = true
			return 0
		}

		if err := st.TendThought(thought, *editedContent, editedNote); err != nil {
			fmt.Fprintf(os.Stderr, "tend: mark tended: %v\n", err)
			return 1
		}
		draftHandled = true

		choice, err := promptChoice(reader, "What would you like to do next?", []string{"keep", "rest", "evolve", "release", "archive"})
		if errors.Is(err, io.EOF) || choice == "keep" {
			return 0
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "tend: %v\n", err)
			return 1
		}

		if choice == "release" {
			return confirmRelease(st, reader, id)
		}
		var next core.State
		switch choice {
		case "rest":
			next = core.StateResting
		case "evolve":
			next = core.StateEvolved
		case "archive":
			next = core.StateArchived
		default:
			fmt.Fprintf(os.Stderr, "tend: unknown choice %q\n", choice)
			return 2
		}

		if err := st.TransitionPostTendResolutionStrict(id, next, nil); err != nil {
			fmt.Fprintf(os.Stderr, "tend: %v\n", err)
			return 1
		}

		return 0
	}
	fmt.Fprintln(os.Stderr, "tend: usage: `peony tend [id]`")
	return 2
}

// promptYesNo asks a yes/no question on stdin and returns the user's choice.
func promptYesNo(reader *bufio.Reader, question string) (bool, error) {
	for {
		fmt.Printf("%s [y/n]: ", question)
		line, err := reader.ReadString('\n')
		if err != nil && (!errors.Is(err, io.EOF) || line == "") {
			return false, fmt.Errorf("read: %w", err)
		}
		s := strings.ToLower(strings.TrimSpace(line))
		switch s {
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			fmt.Fprintln(os.Stderr, "Please answer yes or no.")
		}
	}
}

// promptChoice asks the user to select one of the provided choices and returns the selected value.
func promptChoice(reader *bufio.Reader, question string, choices []string) (string, error) {
	if len(choices) == 0 {
		return "", errors.New("no choices provided")
	}
	allowed := make(map[string]struct{}, len(choices))
	for _, c := range choices {
		allowed[strings.ToLower(strings.TrimSpace(c))] = struct{}{}
	}

	for {
		fmt.Printf("%s (%s): ", question, strings.Join(choices, "/"))
		line, err := reader.ReadString('\n')
		if err != nil && (!errors.Is(err, io.EOF) || line == "") {
			return "", fmt.Errorf("read: %w", err)
		}
		s := strings.ToLower(strings.TrimSpace(line))
		if _, ok := allowed[s]; ok {
			return s, nil
		}
		fmt.Fprintf(os.Stderr, "Please choose one of: %s\n", strings.Join(choices, ", "))
	}
}

// cmdRelease permanently removes a thought (and its event history).
func cmdRelease(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "release: usage: `peony release <id>`")
		return 2
	}

	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id <= 0 {
		fmt.Fprintln(os.Stderr, "release: invalid id")
		return 2
	}

	st, closeDB, err := openStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "release: %v\n", err)
		return 1
	}
	defer closeDB()

	return confirmRelease(st, bufio.NewReader(os.Stdin), id)
}

func confirmRelease(st *storage.Store, reader *bufio.Reader, id int64) int {
	ok, err := promptYesNo(reader, fmt.Sprintf("Release thought #%d? This deletes the thought and its history.", id))
	if err != nil {
		fmt.Fprintf(os.Stderr, "release: %v\n", err)
		return 1
	}
	if !ok {
		return 0
	}

	if err := st.Release(id); err != nil {
		fmt.Fprintf(os.Stderr, "release: %v\n", err)
		return 1
	}

	fmt.Printf("Released #%d.\n", id)
	printReadyNotice(st)
	return 0
}

// cmdEvolve displays evolved thoughts or marks a thought as evolved.
func cmdEvolve(args []string) int {
	if len(args) == 0 {
		st, closeDB, err := openStore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "evolve: %v\n", err)
			return 1
		}
		defer closeDB()

		printReadyNotice(st)
		return paginateThoughts(bufio.NewReader(os.Stdin), 10, 60, func(limit, offset int) ([]core.Thought, error) {
			return st.FilterViewByPagination(limit, offset, core.StateEvolved)
		})
	}
	if len(args) == 1 {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			fmt.Fprintln(os.Stderr, "evolve: invalid id")
			return 2
		}

		st, closeDB, err := openStore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "evolve: %v\n", err)
			return 1
		}
		defer closeDB()

		if err := st.Evolve(id); err != nil {
			fmt.Fprintf(os.Stderr, "evolve: %v\n", err)
			return 1
		}

		fmt.Printf("Evolved #%d.\n", id)
		printReadyNotice(st)
		return 0
	}
	fmt.Fprintln(os.Stderr, "evolve: usage: `peony evolve [id]`")
	return 2
}

func cmdHelp(args []string) int {
	if len(args) == 0 {
		PrintHelp()
		return 0
	}

	filter := strings.ToLower(strings.TrimPrefix(args[0], "--"))

	switch filter {
	case "add":
		fmt.Print(`peony add — capture a thought

Description:
  Captures a new thought and stores it in the captured state.
  The thought will rest for a configured duration before becoming eligible to tend.

Syntax:
  peony add [content]
  peony a [content]

Examples:
  peony add "I wonder if I should learn Rust"
  peony add
  (prompts interactively if no content provided)

`)

	case "view":
		fmt.Print(`peony view — view thoughts

Description:
  View a paginated list of thoughts, a single thought by ID, or filter by state.
  Without arguments, shows every thought.

Syntax:
  peony view [id]
  peony view [--filter | filter]
  peony v [id]

Filters:
  captured, resting, tended, evolved, archived

Examples:
  peony view
  peony view 12
  peony view --archived
  peony view captured

`)

	case "tend":
		fmt.Print(`peony tend — work with thoughts ready for tending

Description:
  Lists thoughts that are eligible to tend, or opens an interactive editor
  to tend a specific thought by ID.

Syntax:
  peony tend [id]
  peony t [id]

Examples:
  peony tend
  peony tend 5

`)

	case "release":
		fmt.Print(`peony release — remove a thought permanently

Description:
  Permanently deletes a thought and its event history from Peony.
  This action cannot be undone.

Syntax:
  peony release <id>
  peony r <id>

Examples:
  peony release 8
  peony r 3

`)

	case "evolve":
		fmt.Print(`peony evolve — mark a thought as evolved

Description:
  Transitions a thought into the evolved state, indicating it has been
  integrated into your wider workflow (e.g., a task manager or notes app).

Syntax:
  peony evolve [id]
  peony e [id]

Examples:
  peony evolve 7
  peony e
  (lists evolved thoughts if no ID provided)

`)

	case "config":
		fmt.Print(`peony config — view and configure defaults

Description:
  View or update configuration settings like editor and settle duration.

Syntax:
  peony config
  peony c
  peony config [--editor | editor]
  peony config [--settle-duration | settle-duration] [duration]

Examples:
  peony config
  peony config --editor
  peony config settle-duration 24h
  peony c --settle-duration=6h

`)

	case "help":
		fmt.Print(`peony help — show help

Description:
  Prints the command overview, or detailed help for one command.

Syntax:
  peony help
  peony help <command>
  peony h <command>

Examples:
  peony help
  peony help view

`)

	case "version":
		fmt.Print(`peony version — show version

Description:
  Prints the version of the peony command.

Syntax:
  peony version
  peony -v
  peony --version

`)

	case "tui":
		fmt.Print(`peony tui — open Bloom, the terminal garden

Description:
  Opens Bloom, Peony's full-screen Bubble Tea interface for browsing,
  tending, searching, filtering, and resolving thoughts.

Syntax:
  peony tui

Optional shell alias:
  bloom

Examples:
  peony tui
  bloom  (if installed with install.sh --alias)

`)

	default:
		fmt.Fprintf(os.Stderr, "No help available for: %s\n", args[0])
		PrintHelp()
		return 2
	}
	return 0
}

// TUIRunner is the function used by Run to start Bloom.
// Tests may replace it to verify dispatch without starting an interactive program.
var TUIRunner = tui.Run

// Run dispatches CLI commands to their corresponding handlers.
func Run(args []string) int {
	if len(args) == 0 {
		PrintHelp()
		return 0
	}

	cmd := strings.ToLower(args[0])
	rest := args[1:]

	switch cmd {
	case "help", "h", "-h", "--help":
		return cmdHelp(rest)

	case "version", "-v", "--version":
		fmt.Println("peony " + version.Current())
		return 0

	case "add", "a":
		return cmdAdd(rest)

	case "view", "v":
		return cmdView(rest)

	case "tend", "t":
		return cmdTend(rest)

	case "release", "r":
		return cmdRelease(rest)

	case "evolve", "e":
		return cmdEvolve(rest)

	case "configure", "config", "c":
		return cmdConfigure(rest)

	case "tui":
		if len(rest) != 0 {
			fmt.Fprintln(os.Stderr, "tui: this command does not accept arguments yet")
			return 2
		}
		return TUIRunner()

	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", args[0])
		PrintHelp()
		return 2
	}
}
