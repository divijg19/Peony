# Peony CLI

Run `peony help` for command help or `peony help <command>` for examples.

| Command | What it does |
| --- | --- |
| `peony add [content]` | Capture a thought from arguments or stdin |
| `peony view [id\|--state]` | List thoughts, show one thought and its history, or filter by state (for example, `--archived`) |
| `peony tend [id]` | List ready thoughts or open one in an editor |
| `peony evolve [id]` | List evolved thoughts or mark one as evolved |
| `peony release <id>` | Confirm permanent deletion of a thought and its history |
| `peony config` | Show the active configuration |
| `peony config --editor` | Select an editor |
| `peony config --settle-duration 18h` | Set how long newly captured or rested thoughts settle |
| `peony tui` | Open [Bloom](TUI.md) |
| `peony version` | Show the installed version |

## Lifecycle

Captured thoughts become eligible to tend after the settle duration (18 hours by default). Tending lets you edit content and record an optional note. A tended thought can rest for another interval, evolve into something useful elsewhere, be archived for later reference, or be released. Releasing removes the thought and its event history without changing other IDs.

## Editor

Peony uses the configured editor first, then `$VISUAL`, `$EDITOR`, or an available terminal fallback. Editor commands accept quoted paths and arguments. `peony tend <id>` opens a temporary draft: the thought goes above the marked separator and an optional note goes below it. Save and close the editor to review the edit. If Peony cannot apply it, it prints the draft’s path so you can recover your work.
