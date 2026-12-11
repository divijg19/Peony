# `Peony`

> A calm, local-first space for unfinished thoughts.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/divijg19/Peony/main/install.sh | bash
```

*<sub>View [install.sh](install.sh) to inspect.</sub>*

Linux and macOS · amd64 and arm64. See [installation](docs/INSTALL.md) for version pins, custom paths, and manual downloads.

The installer adds `bloom` beside `peony`. Use `--no-bloom` for a binary-only install.

Peony gives ideas, questions, and decisions time to settle. Capture a thought, come back when it’s ready, and decide whether to rest, evolve, archive, or release it. Everything stays in a local SQLite database.

## Quick start

```bash
peony add "What would make this project simpler?"
peony view
bloom
```

Run `peony tend` to see thoughts ready for reflection. In Bloom, press `?` for keyboard help.

## Documentation

| Document | What it covers |
| --- | --- |
| [Installation](docs/INSTALL.md) | Installer options, manual installation, and data paths |
| [CLI](docs/CLI.md) | Commands, configuration, and thought lifecycle |
| [Bloom](docs/TUI.md) | Keyboard controls, queue scopes, and search |
| [Roadmap](ROADMAP.md) | Current scope and planned work |

## Development

Build from source with Go 1.26.0 or newer. CI and releases use the latest Go 1.27 patch.

```bash
go build ./cmd/peony
go test -race ./...
```

[MIT License](LICENSE).
