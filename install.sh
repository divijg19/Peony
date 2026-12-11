#!/usr/bin/env bash
set -euo pipefail

REPO="${PEONY_INSTALL_REPO:-divijg19/Peony}"
BASE_URL="${PEONY_INSTALL_BASE_URL:-https://github.com/${REPO}/releases/download}"
LATEST_API_URL="${PEONY_INSTALL_LATEST_API_URL:-https://api.github.com/repos/${REPO}/releases/latest}"
LATEST_PAGE_URL="${PEONY_INSTALL_LATEST_PAGE_URL:-https://github.com/${REPO}/releases/latest}"
BIN_DIR="${PEONY_INSTALL_DIR:-${XDG_BIN_HOME:-}}"
VERSION=""
INSTALL_BLOOM=1
TMP_DIR=""

usage() {
  cat <<'EOF'
Install Peony from a GitHub release.

Usage:
  ./install.sh [--version vX.Y.Z] [--bin-dir DIR] [--no-bloom]
  bash -s -- [options] < install.sh

Options:
  --version TAG              Install a specific release tag. Defaults to the latest release.
  --bin-dir DIR              Install peony into DIR; overrides PEONY_INSTALL_DIR,
                             XDG_BIN_HOME, and the default ~/.local/bin.
  --no-bloom                 Do not create the optional bloom launcher.
  -h, --help                 Show this help text.

Release archives are expected to ship one executable binary:
  peony

The installer requires and verifies the SHA-256 from the release's checksums.txt.
By default it links bloom to peony in the installation directory.
EOF
}

detect_os() {
  case "$(uname -s)" in
    Linux) echo "linux" ;;
    Darwin) echo "darwin" ;;
    *)
      echo "unsupported operating system: $(uname -s)" >&2
      exit 1
      ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *)
      echo "unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac
}

valid_version() {
  [[ "$1" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]]
}

download() {
  curl -fsSL --retry 3 --retry-delay 1 "$@"
}

resolve_version() {
  if [[ -n "${VERSION}" ]]; then
    echo "${VERSION}"
    return
  fi

  if [[ -n "${PEONY_INSTALL_LATEST_TAG:-}" ]]; then
    echo "${PEONY_INSTALL_LATEST_TAG}"
    return
  fi

  local response tag release_url
  response="$(curl -fsSL "${LATEST_API_URL}" 2>/dev/null)" || response=""
  tag="$(printf '%s\n' "${response}" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | sed -n '1p')"
  if ! valid_version "${tag}"; then
    # The web redirect does not use the unauthenticated GitHub API quota.
    release_url="$(download -o /dev/null -w '%{url_effective}' "${LATEST_PAGE_URL}" 2>/dev/null)" || release_url=""
    case "${release_url}" in
      */releases/tag/*) tag="${release_url##*/releases/tag/}" ;;
      *) tag="" ;;
    esac
  fi
  if ! valid_version "${tag}"; then
    echo "failed to resolve the latest Peony release tag; pass --version or check your network" >&2
    exit 1
  fi
  echo "${tag}"
}

asset_name_for() {
  local version="$1"
  local os_name="$2"
  local arch="$3"
  echo "peony_${version}_${os_name}_${arch}.tar.gz"
}

asset_url_for() {
  local version="$1"
  local os_name="$2"
  local arch="$3"
  local asset_name
  asset_name="$(asset_name_for "${version}" "${os_name}" "${arch}")"
  echo "${BASE_URL}/${version}/${asset_name}"
}

checksums_url_for() {
  local version="$1"
  echo "${BASE_URL}/${version}/checksums.txt"
}

require_value() {
  local option="$1"
  local value="${2:-}"
  if [[ -z "${value}" || "${value}" == --* ]]; then
    echo "${option} requires a value" >&2
    usage >&2
    exit 1
  fi
}

verify_checksum() {
  local archive_path="$1"
  local asset_name="$2"
  local checksums_path="$3"
  local expected actual

  expected="$(awk -v asset="${asset_name}" '$2 == asset { print $1 }' "${checksums_path}")"
  if [[ ! "${expected}" =~ ^[0-9a-f]{64}$ ]]; then
    echo "checksums.txt did not contain a single valid SHA-256 for ${asset_name}" >&2
    exit 1
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum < "${archive_path}")"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 < "${archive_path}")"
  else
    echo "cannot verify checksum: sha256sum or shasum is required" >&2
    exit 1
  fi

  if [[ "${actual%% *}" != "${expected}" ]]; then
    echo "checksum mismatch for ${asset_name}" >&2
    exit 1
  fi
}

install_bloom_launcher() {
  local target="${BIN_DIR}/bloom"
  if [[ -L "${target}" && "$(readlink "${target}")" == peony ]]; then
    printf 'Bloom: %s\n' "${target}"
  elif [[ -e "${target}" || -L "${target}" ]]; then
    printf 'Bloom launcher skipped: %s already exists. Run: peony tui\n' "${target}" >&2
  else
    # Link within BIN_DIR so both names always run the same installed binary.
    ln -s peony "${target}"
    printf 'Bloom: %s\n' "${target}"
  fi
}

install_binary() {
  local source_bin="$1"
  local version="$2"
  local target="${BIN_DIR}/peony"
  local staged reported
  mkdir -p "${BIN_DIR}"
  if [[ -d "${target}" ]]; then
    echo "install destination is a directory: ${target}" >&2
    return 1
  fi
  staged="$(mktemp "${BIN_DIR}/.peony.XXXXXX")"
  if ! cp "${source_bin}" "${staged}" || ! chmod 0755 "${staged}"; then
    rm -f "${staged}"
    return 1
  fi
  if ! reported="$("${staged}" version)" || [[ -z "${reported}" ]]; then
    echo "could not run the verified Peony binary" >&2
    rm -f "${staged}"
    return 1
  fi
  if [[ "${reported}" != "peony ${version}" ]]; then
    printf 'warning: release %s reports %s\n' "${version}" "${reported}" >&2
  fi
  if ! mv -f "${staged}" "${target}"; then
    rm -f "${staged}"
    return 1
  fi
  printf 'Installed: %s\nVersion: %s\n' "${target}" "${reported}"
}

path_hint() {
  case ":${PATH:-}:" in
    *":${BIN_DIR}:"*) return 0 ;;
  esac

  printf 'Add %s to your PATH to run Peony by name.\n' "${BIN_DIR}"
}

main() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --version)
        require_value "$1" "${2:-}"
        VERSION="$2"
        shift 2
        ;;
      --bin-dir)
        require_value "$1" "${2:-}"
        BIN_DIR="$2"
        shift 2
        ;;
      --no-bloom)
        INSTALL_BLOOM=0
        shift
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        echo "unknown argument: $1" >&2
        usage >&2
        exit 1
        ;;
    esac
  done

  if [[ -z "${BIN_DIR}" ]]; then
    if [[ -z "${HOME:-}" ]]; then
      echo "HOME is not set; pass --bin-dir or set PEONY_INSTALL_DIR" >&2
      exit 1
    fi
    BIN_DIR="${HOME}/.local/bin"
  fi
  if [[ "${BIN_DIR}" != /* ]]; then
    BIN_DIR="${PWD}/${BIN_DIR}"
  fi
  if ! command -v curl >/dev/null 2>&1; then
    echo "curl is required" >&2
    exit 1
  fi

  local os_name arch version asset_name asset_url checksums_url archive_path checksums_path extract_dir
  os_name="$(detect_os)"
  arch="$(detect_arch)"
  version="$(resolve_version)"
  if ! valid_version "${version}"; then
    echo "invalid Peony release tag: ${version}" >&2
    exit 1
  fi
  asset_name="$(asset_name_for "${version}" "${os_name}" "${arch}")"
  asset_url="$(asset_url_for "${version}" "${os_name}" "${arch}")"
  checksums_url="$(checksums_url_for "${version}")"
  TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/peony-install.XXXXXX")"
  archive_path="${TMP_DIR}/${asset_name}"
  checksums_path="${TMP_DIR}/checksums.txt"
  extract_dir="${TMP_DIR}/extract"
  trap 'rm -rf "${TMP_DIR:-}"' EXIT

  echo "Installing Peony ${version} for ${os_name}/${arch}..."
  download "${asset_url}" -o "${archive_path}"
  download "${checksums_url}" -o "${checksums_path}"
  verify_checksum "${archive_path}" "${asset_name}" "${checksums_path}"
  mkdir -p "${extract_dir}"
  tar -xzf "${archive_path}" -C "${extract_dir}" peony

  if [[ ! -f "${extract_dir}/peony" || -L "${extract_dir}/peony" ]]; then
    echo "release archive did not contain a peony binary" >&2
    exit 1
  fi
  echo "Verified: ${asset_name}"
  install_binary "${extract_dir}/peony" "${version}"

  if [[ "${INSTALL_BLOOM}" -eq 1 ]]; then
    install_bloom_launcher
  fi

  path_hint || true
  printf '\nRun: peony tui\n'
}

# Bash leaves BASH_SOURCE empty when the script is read from a curl pipe.
if [[ "${BASH_SOURCE[0]:-$0}" == "$0" ]]; then
  main "$@"
fi
