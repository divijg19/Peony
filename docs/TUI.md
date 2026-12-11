# Bloom

Run `bloom` (installed by default) or `peony tui` to open Peony’s full-screen terminal interface. Press `?` for in-app help.

- **Ready** shows captured or resting thoughts that can be tended.
- **Resting** shows thoughts still settling.
- **All** shows the full visible queue. Archived thoughts remain available through `peony view --archived`.

| Key | Action |
| --- | --- |
| `j` / `k` or arrows | Move through the queue |
| `Enter` / `Tab` | Focus the detail pane or switch pane focus |
| `h` / `l` | Switch queue scope |
| `a` / `t` | Capture a thought or tend a ready thought |
| `Ctrl+S` | Save while capturing or tending |
| `r` / `e` / `A` | Rest, evolve, or archive the selected thought |
| `x` | Confirm permanent release |
| `/` / `:` | Search or run a Bloom command (`:help` lists commands) |
| `Ctrl+O` | Focus command or search output |
| `R` | Reload |
| `Esc` / `q` | Close the current prompt or quit from browse |

Search matches thought text, states, notes, and IDs within the visible queue. Select a thought to inspect its timing, state, and event history.

If Bloom can't represent the original text in its editor, it leaves the thought untouched. Use `peony tend <id>` to edit it in your external editor.
