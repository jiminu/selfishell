# Troubleshooting

## Command Not Found

Add the default binary directory to the shell path and start a new shell:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

## Platform or Dependency Diagnosis

```sh
selfishell status
```

`status` starts with the current CLI and rollback versions, then checks the
platform, architecture, package manager, C compiler, managed configuration
integrity, installed tools, and Zsh plugin checkouts. Each healthy group is
summarized in one line; problems are listed individually. Before setup, it
checks only the platform, architecture, and package manager. Use
`selfishell status --verbose` for every system check and managed path, and each
tool's installed version, source, and approved version. `selfishell doctor`
remains an alias of `status`.

A tool's source is `selfishell`, `mise`, `homebrew`, `homebrew-cask`, `apt`,
`external` (found, but installed some other way), or `none` when the tool is
missing or its inspection failed. Package-manager versions are reported without
an exact approved version because those repositories control resolution.
`status` returns nonzero when a system check fails, required tools are missing, a Zsh plugin
checkout is missing, modified, or at an unapproved revision, or managed
configuration is not installed, missing, or changed. Optional missing tools
remain informational, including in the summary.
If an installed package manager cannot list its tools, those tools are reported
as `unknown` with the inspection error, and diagnosis continues. Inspection
failures return nonzero even for optional tools; resolve the reported error and
rerun `selfishell status` before deciding whether to install anything. Executables
on PATH are classified as external only when the manager is absent or its
inventory query succeeds. Zsh plugins are listed as required `direct` tools: a
recorded checkout with tracked changes, at another commit, or that Git cannot
inspect is reported as missing, and `update --tools-only` restores it.
Problem groups include a next step, and paths beneath the current home
directory use `~`.

Diagnostics do not check the network or change Selfishell configuration,
state, or tools. They list installed mise tools with `mise ls`, which can
update mise's own cache and tracking metadata.

If installation records exist but the `configured` marker is missing, `status`
reports incomplete setup and exits with code 1 even if every recorded path is
intact. Review any reported changes and backups, resolve the installation
error, then retry `selfishell install`. Tools-only updates require completed setup.

After completed setup, `status` also reports missing installation records for
configuration required on the current platform, including Ghostty when enabled.
Keep existing backups and review the reported records before reinstalling.

## Restricted Network

Standard `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY` variables are inherited.
Use `--skip-packages` for configuration-only setup; see
[update modes](UPDATES.md#update-modes). To download Selfishell releases from a
mirror, see [Company deployment](COMPANY.md#release-mirror).

Release and direct-tool downloads stop when they cannot connect or remain below
the minimum transfer rate. Git clones and Neovim plugin syncs use the same
low-speed limit unless `GIT_HTTP_LOW_SPEED_LIMIT` or `GIT_HTTP_LOW_SPEED_TIME`
is already set. Metadata checks also have a short total deadline.
Slow or high-latency networks can tune the positive-integer values, in seconds
or bytes per second as appropriate:

```sh
export SELFISHELL_CURL_CONNECT_TIMEOUT=20
export SELFISHELL_CURL_LOW_SPEED_LIMIT=256
export SELFISHELL_CURL_LOW_SPEED_TIME=120
export SELFISHELL_CURL_METADATA_MAX_TIME=30
```

Archive downloads deliberately have no fixed total deadline, so a slow but
progressing download can finish. The bootstrap and CLI retry up to three times
if a host or proxy name fails to resolve, a request times out, or the server
returns HTTP 408, 429, 500, 502, 503 or 504. They wait
1, 2 and 4 seconds between attempts, or longer if the server requests it
with `Retry-After`. No retry starts after the first minute. A truncated
download reported by curl (exit 18) stops the operation.

## Windows Terminal cannot find the font

During the first WSL font installation, an already-open Windows Terminal may
warn that it cannot find `JetBrainsMonoNL Nerd Font Mono` once Selfishell adds
its fragment. The running Terminal may not have picked up the newly registered
font yet.

Let installation finish, then close all Windows Terminal windows and reopen
your configured WSL profile. If the font works after restarting, no reinstall
is needed.

If the warning remains, check the installation output for optional font
installation failures and run `selfishell status --verbose`. An installation
with `--skip-packages` does not download or register fonts. Resolve any reported
font installation failure and rerun `selfishell install` without that flag,
then restart Terminal again. If Terminal keeps another font or theme without a
warning, `selfishell status` names the font or dark-mode color scheme in your
Windows Terminal settings that takes precedence. See
[Windows Terminal on WSL](INSTALLATION.md#windows-terminal-on-wsl).

## Clipboard over SSH and on WSL

Over SSH and on WSL, Neovim copies with OSC 52, so a yank reaches your local
or Windows clipboard; WSL has no clipboard tool Neovim can use by default. The
terminal must allow it: Ghostty and Windows Terminal do by default, iTerm2
needs "Applications in terminal may access clipboard", and tmux needs
`set -g set-clipboard on`. Paste local clipboard text with the terminal's paste
shortcut; `p` pastes the last Neovim yank.

## Modified Managed File

For a modified managed file or marked block, an interactive install or update
offers to overwrite or skip it. Overwrite first saves the full file under
`${XDG_STATE_HOME:-$HOME/.local/state}/selfishell/backups`; skip preserves the
file and continues. `--yes` and non-interactive runs never overwrite a detected
modification and stop instead. These checks run before any package or file
change, so a stop leaves everything as it was. `uninstall --purge` keeps these
backups.

Untouched marked blocks from an older Selfishell release are upgraded
automatically. Bytes outside the block markers remain unchanged. Uninstall
still refuses to remove a block that was modified after installation.

If the whole block was deleted or a regular rc file was replaced, run
`selfishell update --tools-only --skip-packages` to add the current block at the
top of the file while preserving the file's other content.
`selfishell install --skip-packages` also repairs it. Uninstall leaves an already absent block and its user file
alone. Incomplete or duplicated markers must still be resolved before retrying.

Install and update reprovision a Zsh plugin checkout whose tracked files were
edited or whose commit moved. An edited Neovim plugin checkout stops them instead, because lazy.nvim
will not check out over local changes: remove that plugin's directory under
`${XDG_DATA_HOME:-$HOME/.local/share}/nvim/lazy`, then retry.

## New Zsh sessions start without Selfishell

If you set `XDG_CONFIG_HOME` only in `~/.zshrc`, the Selfishell block at
the top of that file looks for the configuration before the export runs.
Move the export to `~/.zshenv` outside the Selfishell block, keeping the
[directory used during installation](INSTALLATION.md#files-selfishell-manages).
Open a new terminal to verify the change.

## Stale Shell Tool Initialization

Interactive startup caches fzf, zoxide, and Starship initialization under
`${XDG_CACHE_HOME:-$HOME/.cache}/selfishell` and regenerates it when the tool,
or for Starship its configuration file, changes. If a prompt or key binding
still looks out of date, remove that tool's `*-init.zsh` file there and open a
new shell. See [Startup caches](PERFORMANCE.md#startup-caches).

## Failed CLI Update

A failed download or checksum validation leaves `current` unchanged. After a
successful update, return to the retained release without network access:

```sh
selfishell rollback --yes
```

## Removal and Restore

```sh
selfishell uninstall --dry-run --restore
selfishell uninstall --restore --yes
```

Restore stops if its destination is occupied, preserving both paths.
