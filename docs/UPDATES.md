# Updates and Rollback

`selfishell update` switches to the latest CLI release, then uses that release's
package list to synchronize tools and configuration. If the target release is
already active, it exits without changing anything; use `--tools-only` to
resynchronize the current environment.
The CLI phase installs a checksum-verified native executable; no Go toolchain
is needed on the user's machine.

## Update modes

| Command | Effect |
| --- | --- |
| `selfishell update` | Update the CLI, then synchronize tools and configuration. |
| `selfishell update --cli-only` | Update only the CLI release. |
| `selfishell update --tools-only` | Synchronize the current release's tools and configuration. |
| `selfishell update --skip-packages` | Update the CLI, then apply configuration if the release changed. |
| `selfishell update --tools-only --skip-packages` | Reapply current configuration without network access. |

Tools and configuration synchronize without a separate confirmation. Changes
outside Selfishell blocks are preserved without prompting; for a locally
modified managed file or block, see
[Modified Managed File](TROUBLESHOOTING.md#modified-managed-file).

Add `--yes` for non-interactive confirmation or `--dry-run` to preview the
selected phases without changing tools, configuration, or the active release.
CLI previews without an explicit version still look up the latest release over
the network. Version and tag lookups run in memory without temporary files.
When the CLI would change, the tools preview uses the running release's manifest;
the actual update uses the downloaded target release. The preview identifies
this limitation and does not download that release's configuration.
Use `--version VERSION` to select an exact release; it cannot be combined with
`--tools-only`. Without it, update never moves to an older release: an active
release newer than the latest one, such as a prerelease, is kept.

A successful update reports the version transition, such as
`Selfishell updated: 1.2.10 -> 1.2.14`; release notes are on GitHub.
If the tools/configuration phase fails, the CLI may already have
switched: check `selfishell version` for the active release. Tools-only updates
finish with `Selfishell tools and configuration synchronized.` When managed Zsh
files or loader blocks change, a successful synchronization also suggests opening
a new terminal or running `exec zsh -l`. Unchanged or skipped files and dry-run
do not trigger this notice.

Completed changes remain in place if a later step fails. After resolving the
reported error, retry a failed installation with `selfishell install`, or a failed
tools/configuration update with `selfishell update --tools-only`. These failures
print the retry command and retain `--skip-packages` when it was selected. A plain
`selfishell update` can exit as already up to date after the CLI has switched, so
use `--tools-only` to retry the remaining environment synchronization.

## Tools and configuration

In an interactive terminal, install and update show the current phase on one
line, then list completed tool and configuration changes together. Success labels
are green, warnings and skipped actions yellow, and dry-run previews cyan.
`NO_COLOR=1` disables colors. Redirected output, CI, and `TERM=dumb` use ordinary
lines without animation; dry runs do not create state.

Detailed output from non-interactive tool commands is kept in memory only while
each command runs. Successful output is discarded. Failures show recent command
output immediately, followed by any changes already completed. Ordinary tool
commands show at most the last 8 KiB; Neovim may show its full failure output.
Install and update do not create operation log files.
Apt, Homebrew bootstrap/cask installation, and login-shell changes keep their
normal terminal output so password prompts and installer questions stay visible.

Synchronization installs missing Apt or Homebrew packages from `packages.conf`,
applies approved direct-tool and Git dependency versions from `dependencies.conf`,
synchronizes mise tools and Neovim plugins, and reapplies managed configuration.
`optional` packages in `packages.conf`, including Windows fonts when Windows
Terminal setup was chosen on WSL, and Ghostty when chosen, are attempted
automatically; a failed optional package is reported but does not fail the
whole setup. Required package failures do. Existing Apt and Homebrew packages
are not upgraded; use `brew upgrade` or the operating system's Apt upgrade policy
separately.

Tree-sitter parsers install on first opening their filetype. Selfishell updates
installed parsers once after verifying the Neovim plugins. If you run
`:Lazy sync` manually, run `:TSUpdate` afterward to update the parsers.

During install and update, Selfishell starts headless Neovim without the
caller's `NVIM_APPNAME` and `VIMINIT` so it loads the managed `nvim` profile.
This does not change how you start Neovim in your shell.

Neovim synchronization can remove plugin checkouts no longer used by its
configuration. Before cleanup, Selfishell checks directories absent from the
release's plugin manifest. A non-Git or unreadable checkout, local changes,
or untracked or ignored files stop synchronization and preserve the directory.
Generated `doc/tags` files are excluded from this check.
Move the reported directory outside `nvim/lazy` before retrying if you need to
keep its contents. Clean unused Git checkouts can still be removed.

Selfishell also verifies the bytes of its managed mise executable against the
release's approved checksum. A manual `mise self-update` is replaced with the
approved version on the next tools synchronization. An external mise installation
that Selfishell does not own remains untouched.

Uninstalling with `--purge` leaves installed tools and fonts in place, except
the Zsh plugin checkouts inside the removed `share/selfishell` directory, and
retains their ownership records. Reinstalling Selfishell continues to synchronize these
managed dependencies instead of treating them as external installations; see
[purge](INSTALLATION.md#restore-configuration-and-purge-selfishell) to forget them.

`--skip-packages` skips all package and tool installation when this phase runs,
matching `selfishell install --skip-packages`. CLI-only and already-current
default updates skip the entire phase.

### Zinit before 1.7.0

Releases before 1.7.0 installed the Zsh plugins through Zinit under
`${XDG_DATA_HOME:-$HOME/.local/share}/zinit`. Selfishell 1.7.0 removed a
Selfishell-installed checkout during install and tools updates. An installation
that skipped 1.7.0 keeps that directory; it is no longer read, and you can
delete it by hand unless personal configuration still uses Zinit. Rolling back
to a release before 1.7.0 starts shells without plugins until that release's
own `selfishell install` installs Zinit again.

### Neovim LSP servers

The tools phase checks local installation versions and synchronizes only Selfishell's
eight default servers: lua_ls, pyright, bashls, jsonls, yamlls, tombi, marksman,
and ruff.
Their exact versions are pinned in
`config/shared/nvim/lua/config/languages.lua` as `server@version` entries.
Missing servers are installed; servers already at the approved version are left
alone. A different installed version, including a newer manually installed one,
is replaced with this release's pin. User-added servers and other Mason packages
remain under `:Mason` control.

When every default server is already at its approved version, Selfishell skips
its additional forced registry update. Missing servers, version differences, or
unavailable local information trigger a registry update and a fresh check before
installation. Mason's normal initialization refresh still applies; this does not
make the tools phase or the full update offline.

Run `selfishell update --tools-only` to reapply these pins when the CLI release is
already current. New LSP pins arrive through dependency update PRs and Selfishell
releases. `--cli-only`, `--skip-packages`, and `--dry-run` do not run Mason.
Registry or server installation failures fail the update and skip mise cleanup;
earlier tool and configuration changes may already have applied. Resolve the
reported error and retry with `selfishell update --tools-only`.

### Neovim debug adapters

The common DAP plugins follow the approved commits in `dependencies.conf` and
are synchronized with the other Neovim plugins. Debug adapters installed by
the user through `:DapInstall` or `:Mason` are user-managed Mason packages:
Selfishell does not install, upgrade or remove them during setup or updates.
They remain installed after configuration uninstall and purge. Use `:Mason`
to update or remove them explicitly.

Personal `nvim/lua/plugins/dap_user.lua` settings and project
`.vscode/launch.json` files are not managed resources and are preserved.
`--skip-packages`, CLI-only updates and dry-run do not install debug plugins
or adapters. See [Debugging in Neovim](DEBUGGING.md) for setup and shortcuts.

### Unused mise versions

After successful synchronization, Selfishell runs `mise prune --tools --yes`
for its declared mise tools on the current platform. It registers the current
release's configuration to protect its pins and excludes the previous release's
configuration during cleanup, even if already tracked. Rollback-only tool
versions can be removed; the previous CLI release and its files remain intact.

Versions needed by tracked, trusted project configurations are retained.
Unrelated tools and configuration tracking remain intact. Cleanup also covers
versions installed outside Selfishell: versions used only through environment
variables, one-off `mise exec tool@version`, or untracked projects can be
removed. Record those versions in project configuration and load it with mise
before updating. See [mise prune](https://mise.jdx.dev/cli/prune.html).
When cleanup removes a version, the update notes that open shells should run
`exec zsh -l`: they keep paths to the removed versions, such as Starship's prompt.
Virtualenvs also keep the Python that created them. When cleanup removes a
Python, the update names any Mason package built on it, such as debugpy, with
the `:MasonInstall --force` command that rebuilds it. Rebuild a uv project's
`.venv` with `uv sync`, and reinstall `uv tool` or pipx tools built on that
Python. Global `npm install -g` packages live inside a Node version and are
removed with it.

Cleanup is skipped on installation, rollback, `--cli-only`, `--skip-packages`,
an already-current default update, or incomplete synchronization, including
optional package failures. Configured mise `ignored_config_paths` also disables
cleanup because ignored configurations cannot protect their pins. Cleanup or
retention-preflight failures warn without undoing the successful synchronization.

`--dry-run` describes the cleanup scope without invoking mise or writing its
tracking/cache metadata; it does not list individual deletion candidates.

## CLI releases and rollback

The CLI phase downloads a versioned platform archive, verifies its SHA-256
checksum, and switches `current` only after validation. It retains the active
and previous releases, removing only recognized older inactive releases.
Unknown directories in `releases` and foreign `current` or `previous` links
are preserved. An occupied release-link path or failure to save `previous`
stops the update before activation, keeping the active release intact.
If activation fails after saving `previous`, Selfishell attempts to restore its
original value. Release cleanup is skipped when retention links cannot be read
or validated safely.
Version discovery prefers the latest stable release; if none exists, it accepts
the newest version tag only when that exact release's `VERSION` asset is published.
If a freshly downloaded release activates but the following state commit
fails, the active CLI can have changed even though `update` reports failure.
Check `selfishell version` and rerun the update after resolving the state error.

```sh
selfishell rollback --yes
```

Rollback exchanges `current` and `previous` without network access. It restores
only the CLI, leaving configuration and tools unchanged. Reapplying an older
environment may require downloading tool versions removed by cleanup. Select
an exact retained version with `selfishell rollback VERSION`.
If either release link is occupied by a user path, or the active release cannot
be saved as `previous`, rollback stops before changing `current`.

Release changes do not take a lock, so run one `selfishell update`,
`selfishell rollback`, or bootstrap `install.sh` at a time. Overlapping runs can
prune a release that another run activates, leaving the `selfishell` link
broken; shell startup is unaffected, and rerunning the bootstrap installer
repairs the CLI.

## Approved versions

Direct-tool and Git dependency versions, including exact Zsh and Neovim plugin
commits, are approved in `dependencies.conf`. A repository `lazy-lock.json` is
unnecessary: lazy.nvim's runtime lock lives under Selfishell's state directory,
and updates cannot move plugins beyond approved commits.

`packages.conf` declares mise tool membership; `config/shared/mise.toml` pins
exact defaults. Both manifests change through review and a Selfishell release.
Project-local `mise.toml` files remain outside this lifecycle.

New pins reach users only through a reviewed dependency update and a new
Selfishell release; see
[approved dependency updates](RELEASING.md#approved-dependency-updates) for the
maintainer workflow.

## Status and update notices

`selfishell status` reports local CLI, rollback, system, tool, Zsh plugin, and
managed-resource state without checking the network or available Apt/Homebrew
updates. Use
`selfishell version --available` to check the latest release.

Status also lists and counts installed managed tools whose versions differ from
the current release's approved pins, and suggests `selfishell update --tools-only`.
This is informational and does not change the exit code: CLI-only updates and
rollbacks can intentionally leave earlier tool versions installed. External
installations and Apt/Homebrew versions are excluded. If mise reports multiple
installed current versions, the tool matches when the approved version is among
them. Missing tools and failed inspections retain their existing diagnostics.

Interactive Zsh checks once before the first prompt, reads the installed
`VERSION`, and displays a cached notice for newer releases. Settings anywhere
outside the marked loader block, including below it, are applied before this
check. Metadata refreshes in the background at most once per day;
startup does not wait for a CLI process or network request, and notices never
install updates. Configure notices in `~/.zshrc`, outside the marked loader block:

```zsh
export SELFISHELL_UPDATE_NOTICE=0
# Or keep notices enabled and check every 12 hours.
export SELFISHELL_UPDATE_CHECK_INTERVAL=43200
```

The default interval is 86400 seconds. Restricted-network and offline users
should disable the notice explicitly.
