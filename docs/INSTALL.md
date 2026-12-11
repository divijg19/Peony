# Installing Peony

The [installer](../install.sh) installs the lowercase `peony` executable from GitHub Releases. It supports Linux and macOS on amd64 and arm64. It verifies the archive against the release’s SHA-256 checksums and runs the verified binary’s version command before replacing an existing installation.

## Installer options

The [README](../README.md) has the default installation command. To download and inspect the installer before running it:

```bash
curl -fsSLo install.sh https://raw.githubusercontent.com/divijg19/Peony/main/install.sh
bash install.sh --help
```

| Option | Effect |
| --- | --- |
| `--version TAG` | Install a specific release instead of the latest |
| `--bin-dir DIR` | Override the installation directory |
| `--no-bloom` | Skip creating the `bloom` launcher |

The destination is chosen in this order: `--bin-dir`, `PEONY_INSTALL_DIR`, `XDG_BIN_HOME`, then `~/.local/bin`. Without `--version`, the installer resolves the latest release through GitHub’s API or its latest-release redirect.

## Bloom shortcut

The installer creates a `bloom` symbolic link beside `peony`. Both names use the same binary; `bloom` opens the TUI. The installer leaves shell configuration and any existing unrelated `bloom` entry untouched.

For a binary-only install:

```bash
curl -fsSL https://raw.githubusercontent.com/divijg19/Peony/main/install.sh | bash -s -- --no-bloom
```

Put the installation directory on `PATH`, then run `bloom` or `peony tui`.

## Manual installation

Download your platform’s archive and `checksums.txt` from [GitHub Releases](https://github.com/divijg19/Peony/releases). Check the archive with `sha256sum` (Linux) or `shasum -a 256` (macOS), comparing it with the entry for that exact filename. Extract the archive and put the `peony` executable on your `PATH`.

## Local data

- Database: `$XDG_DATA_HOME/peony/peony.db`, falling back to `~/.local/share/peony/peony.db`. Set `PEONY_DB_PATH` to use a different file.
- Configuration: `$XDG_CONFIG_HOME/peony/config.json`, falling back to `~/.config/peony/config.json`.

Peony 0.9 uses a single SQLite format. It refuses older database files and leaves them intact. Point `PEONY_DB_PATH` to a new file to start fresh.
