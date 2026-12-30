#!/usr/bin/env bash

set -euo pipefail

SELFISHELL_RELEASE_ROOT="${SELFISHELL_RELEASE_ROOT:-https://github.com/jiminu/selfishell/releases}"
SELFISHELL_CURL_CONNECT_TIMEOUT="${SELFISHELL_CURL_CONNECT_TIMEOUT:-10}"
SELFISHELL_CURL_LOW_SPEED_LIMIT="${SELFISHELL_CURL_LOW_SPEED_LIMIT:-1024}"
SELFISHELL_CURL_LOW_SPEED_TIME="${SELFISHELL_CURL_LOW_SPEED_TIME:-30}"
SELFISHELL_CURL_METADATA_MAX_TIME="${SELFISHELL_CURL_METADATA_MAX_TIME:-15}"
SELFISHELL_TEMP_DIR=""
SELFISHELL_STAGING_DIR=""

# Bootstrap gates colors separately for each stream.
if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
  SELFISHELL_COLOR_GREEN=$'\033[32m'
  SELFISHELL_COLOR_YELLOW=$'\033[33m'
  SELFISHELL_COLOR_CYAN=$'\033[36m'
  SELFISHELL_COLOR_BOLD=$'\033[1m'
  SELFISHELL_COLOR_RESET=$'\033[0m'
else
  SELFISHELL_COLOR_GREEN=
  SELFISHELL_COLOR_YELLOW=
  SELFISHELL_COLOR_CYAN=
  SELFISHELL_COLOR_BOLD=
  SELFISHELL_COLOR_RESET=
fi
if [[ -t 2 && -z "${NO_COLOR:-}" ]]; then
  SELFISHELL_COLOR_RED_STDERR=$'\033[31m'
  SELFISHELL_COLOR_RESET_STDERR=$'\033[0m'
else
  SELFISHELL_COLOR_RED_STDERR=
  SELFISHELL_COLOR_RESET_STDERR=
fi

bootstrap_error() {
  printf '%sselfishell installer:%s %s\n' "$SELFISHELL_COLOR_RED_STDERR" "$SELFISHELL_COLOR_RESET_STDERR" "$*" >&2
}

bootstrap_cleanup() {
  if [[ -n "$SELFISHELL_TEMP_DIR" && -d "$SELFISHELL_TEMP_DIR" ]]; then
    rm -rf "$SELFISHELL_TEMP_DIR"
  fi
  if [[ -n "$SELFISHELL_STAGING_DIR" && -d "$SELFISHELL_STAGING_DIR" ]]; then
    rm -rf "$SELFISHELL_STAGING_DIR"
  fi
}

bootstrap_help() {
  cat <<'EOF'
Usage:
  install.sh [--version VERSION] [--prefix PATH] [--setup] [--yes]
             [--skip-packages]

Options:
  --version VERSION  Install an exact Selfishell release
  --prefix PATH      Installation prefix (default: $HOME/.local)
  --setup            Run 'selfishell install' after installing the CLI
  --yes              With --setup, accept default or saved choices without questions
  --skip-packages    Pass configuration-only mode to setup
  --help             Show this help
EOF
}

bootstrap_platform() {
  local system_name="${SELFISHELL_BOOTSTRAP_OS:-$(uname -s)}"

  case "$system_name" in
    Darwin) printf 'macos\n' ;;
    Linux) printf 'linux\n' ;;
    *)
      bootstrap_error "Unsupported operating system: $system_name"
      return 1
      ;;
  esac
}

bootstrap_architecture() {
  local machine_arch="${SELFISHELL_BOOTSTRAP_ARCH:-$(uname -m)}"

  case "$machine_arch" in
    arm64 | aarch64) printf 'arm64\n' ;;
    x86_64 | amd64) printf 'amd64\n' ;;
    *)
      bootstrap_error "Unsupported architecture: $machine_arch"
      return 1
      ;;
  esac
}

bootstrap_sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    bootstrap_error "A SHA-256 tool is required (sha256sum or shasum)."
    return 1
  fi
}

bootstrap_version_is_valid() {
  local version="${1:-}"
  local prerelease identifier
  local identifiers=()

  [[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-([0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*))?$ ]] ||
    return 1
  [[ "$version" == *-* ]] || return 0

  prerelease="${version#*-}"
  IFS=. read -r -a identifiers <<<"$prerelease"
  for identifier in "${identifiers[@]}"; do
    if [[ "$identifier" =~ ^[0-9]+$ && "$identifier" != 0 && "$identifier" == 0* ]]; then
      return 1
    fi
  done
}

bootstrap_validate_version() {
  bootstrap_version_is_valid "$1" || {
    bootstrap_error "Invalid semantic version: $1"
    return 1
  }
}

# Checked before any download, so a missing curl or a bad setting is not
# reported as a network failure.
bootstrap_curl_preflight() {
  local value

  if ! command -v curl >/dev/null 2>&1; then
    bootstrap_error "curl is required to download Selfishell. Install curl, then rerun the installer."
    return 1
  fi
  for value in "$SELFISHELL_CURL_CONNECT_TIMEOUT" "$SELFISHELL_CURL_LOW_SPEED_LIMIT" \
    "$SELFISHELL_CURL_LOW_SPEED_TIME" "$SELFISHELL_CURL_METADATA_MAX_TIME"; do
    if [[ ! "$value" =~ ^0*[1-9][0-9]*$ ]]; then
      bootstrap_error "Curl timeout and speed settings must be positive integers."
      return 2
    fi
  done
}

bootstrap_curl() {
  local mode="$1"
  local arguments=()
  shift

  # curl 8.14.1 can return success for truncated files with built-in retries.
  # Override any .curlrc retry count and check each attempt ourselves.
  arguments=(
    --connect-timeout "$SELFISHELL_CURL_CONNECT_TIMEOUT"
    --speed-limit "$SELFISHELL_CURL_LOW_SPEED_LIMIT"
    --speed-time "$SELFISHELL_CURL_LOW_SPEED_TIME"
    --retry 0
  )
  case "$mode" in
    metadata) arguments+=(--max-time "$SELFISHELL_CURL_METADATA_MAX_TIME") ;;
    transfer) ;;
    *)
      bootstrap_error "Unknown curl mode: $mode"
      return 2
      ;;
  esac

  local status_file="$SELFISHELL_TEMP_DIR/curl-status"
  local deadline=$((SECONDS + 60)) attempt=0 code response http after delay
  while true; do
    code=0
    curl -fsSL "${arguments[@]}" --write-out '%{http_code} %header{retry-after}' "$@" >"$status_file" || code=$?
    response="$(<"$status_file")"
    http="${response%% *}"
    after="${response#* }"
    case "$code:$http" in
      0:[45][0-9][0-9]) code=22 ;;
    esac
    case "$code:$http" in
      5:* | 6:* | 28:* | 22:408 | 22:429 | 22:500 | 22:502 | 22:503 | 22:504) ;;
      *) return "$code" ;;
    esac
    ((attempt < 3)) || return "$code"
    delay=$((1 << attempt))
    local wait_seconds=0 until_epoch
    if [[ "$after" =~ ^0*([0-9]+)$ ]]; then
      after="${BASH_REMATCH[1]}"
      # Reject delays of 100 seconds or more before arithmetic to avoid overflow.
      ((${#after} <= 2)) || return "$code"
      wait_seconds=$((10#$after))
    elif [[ "$after" == *,*GMT ]] &&
      until_epoch="$(LC_ALL=C date -u -j -f '%a, %d %b %Y %T GMT' "$after" +%s 2>/dev/null ||
        LC_ALL=C date -u -d "$after" +%s 2>/dev/null)"; then
      wait_seconds=$((until_epoch - $(date +%s)))
    fi
    if ((wait_seconds > delay)); then
      delay=$wait_seconds
    fi
    ((SECONDS + delay < deadline)) || return "$code"
    sleep "$delay" || return "$code"
    attempt=$((attempt + 1))
  done
}

# A retry truncates an output file but would append to a partial response on stdout.
bootstrap_metadata() {
  local output="$SELFISHELL_TEMP_DIR/metadata"

  rm -f "$output"
  bootstrap_curl metadata "$@" -o "$output" || return
  [[ ! -f "$output" ]] || cat "$output"
}

# Earlier lines may belong to attempts a retry already replaced.
bootstrap_curl_error() {
  awk 'NF { line = $0 } END { if (line != "") print line }' "$1" 2>/dev/null || true
}

bootstrap_download() {
  local version="$1"
  local url="$2"
  local output="$3"
  local error_file="$SELFISHELL_TEMP_DIR/curl-error"
  local reason

  if bootstrap_curl transfer "$url" -o "$output" 2>"$error_file"; then
    return
  fi
  reason="$(bootstrap_curl_error "$error_file")"
  bootstrap_error "Unable to download Selfishell $version from $url${reason:+: $reason}"
  return 1
}

# Appends each curl error to error_file; the caller reports the latest one.
bootstrap_latest_version() {
  local error_file="$1"
  local official_root="https://github.com/jiminu/selfishell/releases"
  local api_url response version published_version

  if version="$(bootstrap_metadata "$SELFISHELL_RELEASE_ROOT/latest/download/VERSION" 2>>"$error_file")"; then
    version="${version#v}"
    [[ -n "$version" ]] && {
      printf '%s\n' "$version"
      return
    }
  fi

  [[ "$SELFISHELL_RELEASE_ROOT" == "$official_root" || -n "${SELFISHELL_RELEASE_TAGS_API_URL:-}" ]] || return 1
  api_url="${SELFISHELL_RELEASE_TAGS_API_URL:-https://api.github.com/repos/jiminu/selfishell/tags?per_page=1}"
  response="$(bootstrap_metadata \
    -H 'Accept: application/vnd.github+json' \
    -H 'X-GitHub-Api-Version: 2022-11-28' \
    "$api_url" 2>>"$error_file")" || return 1
  version="$(printf '%s\n' "$response" | sed -n \
    -e 's/.*"name"[[:space:]]*:[[:space:]]*"v\{0,1\}\([^"]*\)".*/\1/p' | sed -n '1p')"
  [[ -n "$version" ]] || return 1
  published_version="$(bootstrap_metadata "$SELFISHELL_RELEASE_ROOT/download/v${version}/VERSION" 2>>"$error_file")" || return 1
  published_version="${published_version#v}"
  [[ "$published_version" == "$version" ]] || return 1
  printf '%s\n' "$version"
}

bootstrap_atomic_link() {
  local link_target="$1"
  local link_path="$2"
  local temporary_link="${link_path}.tmp.$$"
  local suffix=0

  if [[ -e "$link_path" && ! -L "$link_path" ]]; then
    bootstrap_error "Refusing to replace non-link path: $link_path"
    return 1
  fi

  while [[ -e "$temporary_link" || -L "$temporary_link" ]]; do
    suffix=$((suffix + 1))
    temporary_link="${link_path}.tmp.$$.${suffix}"
  done

  ln -s "$link_target" "$temporary_link" || return
  if mv -fT "$temporary_link" "$link_path" 2>/dev/null; then
    return
  fi
  mv -fh "$temporary_link" "$link_path"
}

bootstrap_validate_link_path() {
  if [[ -e "$1" && ! -L "$1" ]]; then
    bootstrap_error "Refusing to replace non-link path: $1"
    return 1
  fi
}

bootstrap_validate_release_link() {
  local link_path="$1"
  local target version

  bootstrap_validate_link_path "$link_path" || return 1
  [[ -L "$link_path" ]] || return 0
  target="$(readlink "$link_path")"
  version="${target#releases/}"
  if [[ "$target" != "releases/$version" ]] || ! bootstrap_version_is_valid "$version"; then
    bootstrap_error "Refusing to replace foreign release link: $link_path"
    return 1
  fi
}

# The CLI link is replaced only when it already points at this installation.
bootstrap_validate_cli_link() {
  local link_path="$1"
  local expected_target="$2"
  local prefix="$3"
  local target normalized

  bootstrap_validate_link_path "$link_path" || return 1
  [[ -L "$link_path" ]] || return 0
  # Keep any trailing newlines in the target through command substitution.
  target="$(readlink -n "$link_path" && printf .)" || return 1
  target="${target%.}"
  # Older installers kept trailing prefix slashes. Match only that boundary.
  normalized="$target"
  while [[ "$normalized" == "$prefix//"* ]]; do
    normalized="$prefix${normalized#"$prefix/"}"
  done
  if [[ "$normalized" != "$expected_target" ]]; then
    bootstrap_error "Refusing to replace $link_path, which points to $target; remove it to install."
    return 1
  fi
}

# sfs is optional, so another program's sfs is left alone rather than failing.
bootstrap_sfs_link_is_ours() {
  [[ ! -e "$1" && ! -L "$1" ]] && return 0
  [[ -L "$1" && "$(readlink "$1")" == selfishell ]]
}

# Rejects FIFOs, devices, sockets, and any symlink but an existing sibling (the
# build ships bin/sfs -> selfishell); other targets could escape the release.
bootstrap_reject_unexpected_members() {
  local staging="$1"
  local unexpected link target

  unexpected="$(find "$staging" ! -type f ! -type d ! -type l)"
  if [[ -n "$unexpected" ]]; then
    bootstrap_error "Release archive contains unsupported file types."
    return 1
  fi

  while IFS= read -r link; do
    target="$(readlink "$link")"
    case "$target" in
      /* | .. | ../* | */.. | */../*)
        bootstrap_error "Release archive contains a link pointing outside the release."
        return 1
        ;;
    esac
    if [[ ! -e "$link" ]]; then
      bootstrap_error "Release archive contains a dangling link."
      return 1
    fi
  done < <(find "$staging" -type l)
}

bootstrap_prune_releases() {
  local releases_dir="$1"
  local current_target="$2"
  local previous_target="$3"
  local release_dir release_name staging_dir staging_name staging_version staging_suffix

  current_target="${current_target##*/}"
  previous_target="${previous_target##*/}"
  # Remove only old staging with a valid release version in its name.
  while IFS= read -r -d '' staging_dir; do
    staging_name="${staging_dir##*/}"
    staging_version="${staging_name#.}"
    staging_version="${staging_version%%.tmp.*}"
    staging_suffix="${staging_name#*.tmp.}"
    [[ -n "$staging_suffix" ]] || continue
    bootstrap_version_is_valid "$staging_version" || continue
    rm -rf "$staging_dir"
  done < <(find "$releases_dir" -mindepth 1 -maxdepth 1 -type d -name '.*.tmp.*' -mmin +1440 -print0 2>/dev/null)
  for release_dir in "$releases_dir"/*; do
    [[ -d "$release_dir" && ! -L "$release_dir" ]] || continue
    release_name="${release_dir##*/}"
    [[ "$release_name" == "$current_target" || "$release_name" == "$previous_target" ]] && continue
    bootstrap_version_is_valid "$release_name" || continue
    [[ -f "$release_dir/VERSION" && ! -L "$release_dir/VERSION" && "$(<"$release_dir/VERSION")" == "$release_name" ]] || continue
    [[ -d "$release_dir/bin" && ! -L "$release_dir/bin" ]] || continue
    [[ -f "$release_dir/bin/selfishell" && ! -L "$release_dir/bin/selfishell" && -x "$release_dir/bin/selfishell" ]] || continue
    rm -rf "$release_dir"
    printf '%sRemoved inactive Selfishell release:%s %s\n' "$SELFISHELL_COLOR_GREEN" "$SELFISHELL_COLOR_RESET" "$release_name"
  done
}

bootstrap_print_path_guidance() {
  local bin_dir="$1"

  printf '\n%sSelfishell is installed, but %s is not in PATH.%s\n' "$SELFISHELL_COLOR_YELLOW" "$bin_dir" "$SELFISHELL_COLOR_RESET"
  printf 'Run this in the current shell:\n'
  # Print a command for the user; do not expand the installer's PATH here.
  # shellcheck disable=SC2016
  printf '  %sexport PATH="%s:$PATH"%s\n' "$SELFISHELL_COLOR_BOLD" "$bin_dir" "$SELFISHELL_COLOR_RESET"
  printf 'Add this command to your shell startup file to configure future sessions.\n'
  printf 'Or continue without changing PATH:\n'
  printf '  %s%s/selfishell install%s\n' "$SELFISHELL_COLOR_BOLD" "$bin_dir" "$SELFISHELL_COLOR_RESET"
}

main() {
  local version=""
  local prefix="${HOME}/.local"
  local setup=0
  local assume_yes=0
  local skip_packages=0
  local platform
  local architecture
  local release_url
  local archive_name
  local archive_file
  local checksum_file
  local expected_checksum
  local actual_checksum
  local share_dir
  local releases_dir
  local release_dir
  local staging_dir
  local bin_dir
  local setup_args=()
  local current_target=""
  local current_version=""
  local previous_target=""
  local saved_previous_target=""
  local previous_changed=0
  local activation_status
  local install_sfs=1
  local nested_staging
  local reason

  while (("$#" > 0)); do
    case "$1" in
      --version)
        shift
        (("$#" > 0)) || {
          bootstrap_error "--version requires a value"
          return 2
        }
        version="${1#v}"
        [[ -n "$version" ]] || {
          bootstrap_error "Invalid semantic version: $1"
          return 2
        }
        ;;
      --prefix)
        shift
        (("$#" > 0)) || {
          bootstrap_error "--prefix requires a path"
          return 2
        }
        prefix="$1"
        ;;
      --setup) setup=1 ;;
      --yes) assume_yes=1 ;;
      --skip-packages) skip_packages=1 ;;
      help | --help | -h)
        bootstrap_help
        return
        ;;
      *)
        bootstrap_error "Unknown option: $1"
        return 2
        ;;
    esac
    shift
  done

  [[ "$prefix" == /* ]] || {
    bootstrap_error "--prefix must be an absolute path: $prefix"
    return 2
  }
  # Both paths below supply their own leading slash, including for --prefix /.
  while [[ "$prefix" == */ ]]; do
    prefix="${prefix%/}"
  done
  if [[ "$setup" != "1" ]] && [[ "$assume_yes" == "1" || "$skip_packages" == "1" ]]; then
    printf 'selfishell installer: warning: --yes and --skip-packages apply only with --setup; ignoring them.\n' >&2
  fi

  platform="$(bootstrap_platform)"
  architecture="$(bootstrap_architecture)"
  bootstrap_curl_preflight

  SELFISHELL_TEMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/selfishell-install.XXXXXX")"
  # A signal must stop the install, not only clean up: continuing could still activate.
  trap bootstrap_cleanup EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM

  if [[ -z "$version" ]]; then
    version="$(bootstrap_latest_version "$SELFISHELL_TEMP_DIR/curl-error")" || {
      reason="$(bootstrap_curl_error "$SELFISHELL_TEMP_DIR/curl-error")"
      bootstrap_error "Unable to determine the latest Selfishell release${reason:+: $reason}. Use --version VERSION to select one."
      return 1
    }
  fi
  bootstrap_validate_version "$version"

  release_url="$SELFISHELL_RELEASE_ROOT/download/v${version}"
  archive_name="selfishell-${version}-${platform}-${architecture}.tar.gz"
  archive_file="$SELFISHELL_TEMP_DIR/$archive_name"
  checksum_file="$SELFISHELL_TEMP_DIR/SHA256SUMS"

  printf '%sDownloading Selfishell %s for %s/%s%s\n' "$SELFISHELL_COLOR_CYAN" "$version" "$platform" "$architecture" "$SELFISHELL_COLOR_RESET"
  bootstrap_download "$version" "$release_url/$archive_name" "$archive_file"
  bootstrap_download "$version" "$release_url/SHA256SUMS" "$checksum_file"

  # Collapse agreeing checksum entries; conflicting duplicates still fail verification.
  expected_checksum="$(awk -v archive="$archive_name" '$2 == archive { print $1 }' "$checksum_file" | sort -u)"
  if [[ -z "$expected_checksum" || "$expected_checksum" == *[!0-9a-fA-F]* ]]; then
    bootstrap_error "No valid checksum found for $archive_name"
    return 1
  fi
  actual_checksum="$(bootstrap_sha256 "$archive_file")"
  if [[ "$actual_checksum" != "$expected_checksum" ]]; then
    bootstrap_error "Checksum mismatch for $archive_name"
    return 1
  fi

  share_dir="$prefix/share/selfishell"
  releases_dir="$share_dir/releases"
  release_dir="$releases_dir/$version"
  bin_dir="$prefix/bin"
  bootstrap_validate_release_link "$share_dir/current"
  bootstrap_validate_release_link "$share_dir/previous"
  bootstrap_validate_cli_link "$bin_dir/selfishell" "$share_dir/current/bin/selfishell" "$prefix"
  if ! bootstrap_sfs_link_is_ours "$bin_dir/sfs"; then
    printf '%sLeaving %s in place; it is not the Selfishell sfs link.%s\n' \
      "$SELFISHELL_COLOR_YELLOW" "$bin_dir/sfs" "$SELFISHELL_COLOR_RESET"
    install_sfs=0
  fi
  mkdir -p "$releases_dir" "$bin_dir"

  if [[ -e "$release_dir" || -L "$release_dir" ]]; then
    if [[ ! -d "$release_dir" || -L "$release_dir" ]]; then
      bootstrap_error "Release path is not a directory: $release_dir"
      return 1
    fi
    if [[ ! -r "$release_dir/VERSION" || "$(<"$release_dir/VERSION")" != "$version" || ! -f "$release_dir/bin/selfishell" || ! -x "$release_dir/bin/selfishell" ]]; then
      bootstrap_error "Existing release is incomplete: $release_dir"
      return 1
    fi
    printf '%sRelease already installed:%s %s\n' "$SELFISHELL_COLOR_CYAN" "$SELFISHELL_COLOR_RESET" "$release_dir"
  else
    staging_dir="$(mktemp -d "$releases_dir/.${version}.tmp.XXXXXX")"
    SELFISHELL_STAGING_DIR="$staging_dir"
    tar -xzf "$archive_file" -C "$staging_dir"
    bootstrap_reject_unexpected_members "$staging_dir" || return 1
    if [[ ! -r "$staging_dir/VERSION" || "$(<"$staging_dir/VERSION")" != "$version" || ! -f "$staging_dir/bin/selfishell" || ! -x "$staging_dir/bin/selfishell" ]]; then
      bootstrap_error "Release archive is invalid or has the wrong version."
      return 1
    fi
    mv "$staging_dir" "$release_dir"
    SELFISHELL_STAGING_DIR=""
    # A concurrent install that created the release first receives this staging inside it.
    nested_staging="$release_dir/${staging_dir##*/}"
    [[ ! -d "$nested_staging" ]] || rm -rf "$nested_staging"
  fi

  bootstrap_validate_release_link "$share_dir/current"
  bootstrap_validate_release_link "$share_dir/previous"
  [[ ! -L "$share_dir/current" ]] || current_target="$(readlink "$share_dir/current")"
  [[ ! -L "$share_dir/previous" ]] || previous_target="$(readlink "$share_dir/previous")"
  saved_previous_target="$previous_target"
  current_version="${current_target##*/}"
  if [[ -n "$current_target" && "$current_version" != "$version" ]]; then
    bootstrap_atomic_link "$current_target" "$share_dir/previous"
    previous_target="$current_target"
    previous_changed=1
  fi
  if bootstrap_atomic_link "releases/$version" "$share_dir/current"; then
    :
  else
    activation_status=$?
    if [[ "$previous_changed" == 1 ]]; then
      # Restore only the link this activation wrote; a replacement is user data.
      if [[ ! -L "$share_dir/previous" || "$(readlink "$share_dir/previous")" != "$current_target" ]]; then
        bootstrap_error "warning: Failed to restore the previous release link: previous release link changed during activation."
      elif [[ -n "$saved_previous_target" ]]; then
        bootstrap_atomic_link "$saved_previous_target" "$share_dir/previous" ||
          bootstrap_error "warning: Failed to restore the previous release link: $share_dir/previous"
      else
        rm "$share_dir/previous" ||
          bootstrap_error "warning: Failed to restore the previous release link: $share_dir/previous"
      fi
    fi
    return "$activation_status"
  fi
  bootstrap_atomic_link "$share_dir/current/bin/selfishell" "$bin_dir/selfishell"
  [[ "$install_sfs" == 0 ]] || bootstrap_atomic_link selfishell "$bin_dir/sfs"
  bootstrap_prune_releases "$releases_dir" "releases/$version" "$previous_target"

  printf '%sInstalled Selfishell %s%s\n' "$SELFISHELL_COLOR_GREEN" "$version" "$SELFISHELL_COLOR_RESET"
  if [[ ":$PATH:" != *":$bin_dir:"* ]]; then
    bootstrap_print_path_guidance "$bin_dir"
  fi

  if [[ "$setup" == "1" ]]; then
    setup_args=(install)
    [[ "$skip_packages" == "1" ]] && setup_args+=(--skip-packages)
    [[ "$assume_yes" == "1" ]] && setup_args+=(--yes)
    if [[ "$assume_yes" == "1" || -t 0 ]]; then
      "$bin_dir/selfishell" "${setup_args[@]}"
    elif { : </dev/tty; } 2>/dev/null; then
      # A piped bootstrap reads the script on stdin; setup reads answers from
      # the controlling terminal instead. Keep --yes usable without a terminal.
      "$bin_dir/selfishell" "${setup_args[@]}" </dev/tty
    else
      bootstrap_error "--setup requires an interactive terminal; use --setup --yes for non-interactive installation."
      return 2
    fi
  fi
}

main "$@"
