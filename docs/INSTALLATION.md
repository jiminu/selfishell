# Installation

Selfishell targets macOS 13 or newer, Ubuntu 24.04 LTS, and Ubuntu on WSL 2
on AMD64 or ARM64. The installed CLI is prebuilt and does not require Go.
The public bootstrap installs the CLI in the current user's home directory and
does not require root access.

```sh
curl -fsSL https://raw.githubusercontent.com/jiminu/selfishell/main/install.sh | bash -s -- --setup
```

`--setup` runs `selfishell install` to set up the complete development environment.
It reads confirmation and terminal choices from your terminal, including when the
bootstrap script is piped to Bash. Saved choices are reused on later installs.
Without an interactive terminal, use `--setup --yes`.

Installation shows the current phase and finishes with a grouped change summary.
See [progress output](UPDATES.md#tools-and-configuration) for details,
including plain output in CI and how tool failures appear.

## Files Selfishell manages

Managed defaults live under `~/.config/selfishell`. Paths under `~/.config`
follow `XDG_CONFIG_HOME`. If you use a custom directory, export
`XDG_CONFIG_HOME` in the parent environment or in `~/.zshenv` outside the
Selfishell block. Use the same value during installation and in new shells.
The [Zsh loader](#zsh-integration) runs at the top of `~/.zshrc`, before
any export later in that file.

`selfishell install` manages the following paths.

| Path | Change | Existing content |
| --- | --- | --- |
| `~/.zshrc`, `~/.zprofile`, `~/.zshenv`, `~/.vimrc` | Marked block added at the top | Kept below the block |
| `~/.config/ghostty/config.ghostty` (macOS, if Ghostty is chosen) | Marked block added at the top | Kept below the block |
| `~/.config/nvim` | Link to `~/.config/selfishell/nvim` | Moved to a backup |
| `~/.config/starship.toml` | Link to `~/.config/selfishell/starship.toml` | Moved to a backup |
| `~/.config/mise/conf.d/selfishell.toml` | Link to `~/.config/selfishell/mise/selfishell.toml` | Moved to a backup |
| `~/.config/mise/config.toml` | Created empty if absent | Never changed |
| Windows Terminal `Fragments/Selfishell` (WSL, if chosen) | Fragment setting the distro profile's font and `Dark+`; `settings.json` is not edited | Backed up to the state directory |
| Files under `~/.config/selfishell` | Managed copies, checksummed | Moved to a backup |

A backup sits beside its original path as `<path>.backup.<timestamp>`, with a
numeric suffix when that name is taken, and reinstalling keeps the original
backup. Adding a block makes no backup because the rest of the file stays in
place. A block target that is a symbolic link, such as a `~/.zshrc` managed by
a dotfiles tool, stops installation before any change. See
[Uninstallation](#uninstallation) to remove these changes and restore backups.

Tools install separately: the pinned mise binary at `~/.local/bin/mise`, Zsh
plugin checkouts under `${XDG_DATA_HOME:-$HOME/.local/share}/selfishell/zsh-plugins`,
and mise tools and Neovim plugins under `~/.local/share`. If you customize
`XDG_DATA_HOME`, export it before `~/.zshrc` runs so Zsh can find the plugins.

## Reinstallation

To reapply the current environment, run `selfishell install` again. Saved
terminal choices and original backups are reused. For configuration only,
use `selfishell install --skip-packages`; see
[modified managed files](TROUBLESHOOTING.md#modified-managed-file) for conflict
handling and missing-block repair.

After installing or changing Zsh files or their loader blocks, Selfishell
suggests opening a new terminal or running `exec zsh -l` to load them. An
unchanged reapplication, skipped personal changes, and dry-run do not show this
notice.

If you need to remove the installation before starting over, keep a separate
copy of personal configuration and any backups you need. Use the
[uninstall procedure](#uninstallation) to preview and restore managed paths
before explicitly purging the CLI. Resolve any reported conflicts first; do
not delete configuration or state directories by hand. Then follow the normal
installation steps.

Reinstalling Selfishell does not require removing Homebrew, Apt or mise tools.

## Verification coverage

CI executes Selfishell on macOS ARM64 and Ubuntu 24.04 AMD64. The Linux ARM64
and macOS AMD64 archives are built but not executed, and WSL 2 is covered only
by isolated tests. Opt-in native checks cover read-only PowerShell/path
interoperability and writing and removing a fragment in a private Windows
temporary directory; they do not change Windows Terminal settings, install
fonts, or write font registry entries. See
[verification coverage](../CONTRIBUTING.md#verification-coverage) for the exact
CI jobs.

## Bootstrap options

Pass options to the bootstrap after `bash -s --`:

| Option | Effect |
| --- | --- |
| `--version VERSION` | Install an exact release; never falls back to the latest one. |
| `--prefix PATH` | Absolute installation prefix; default `~/.local`. |
| `--setup` | Run `selfishell install` after installing the CLI. |
| `--yes` | With `--setup`, accept default or saved choices without asking. |
| `--skip-packages` | With `--setup`, pass `--skip-packages` to `selfishell install`. |

The bootstrap installs only the CLI unless `--setup` is supplied; without it,
`--yes` and `--skip-packages` are ignored with a warning.
Version discovery prefers the latest stable release and otherwise uses the
newest version tag only after its exact `VERSION` release asset is published.

### Configure the CLI directory in PATH

If `~/.local/bin` is missing from `PATH`, the installer prints commands for the
current shell and an absolute command that works immediately. The installer
never modifies shell startup files. To make the CLI available in future
sessions, add the following line to your shell startup file:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

### Install only the CLI

To install the CLI now and configure the environment later:

```sh
curl -fsSL https://raw.githubusercontent.com/jiminu/selfishell/main/install.sh | bash
```

When ready, run `selfishell install` from an interactive terminal.

### Install without setup questions

For CI or installation with the recommended choices:

```sh
curl -fsSL https://raw.githubusercontent.com/jiminu/selfishell/main/install.sh |
  bash -s -- --setup --yes
```

On the first installation, `--yes` accepts Ghostty installation/configuration on
macOS and Windows Terminal integration on WSL when a target profile is available.
Previously saved choices, including refusals, are reused. System operations may
still require a password; `--yes` skips Selfishell questions, not authentication.

When the login shell is not already Zsh, the managed install step offers to
change it to the Zsh listed in `/etc/shells`; `--yes` accepts the offer.
`chsh` then asks for your password on the terminal. Without a terminal, the
install prints the `chsh -s` command to run yourself.

### Install an exact release

Use an exact release in controlled environments. Fetch the bootstrap from the
release tag as well, so the script and the archive come from the same reviewed
release; the `main` URL in Quick Start always runs the current bootstrap:

```sh
curl -fsSL https://raw.githubusercontent.com/jiminu/selfishell/v<version>/install.sh |
  bash -s -- --version <version>
selfishell install --yes
```

The archive is downloaded to a temporary directory, checked against the
release's `SHA256SUMS`, and then installed under
`~/.local/share/selfishell/releases/<version>`. Existing non-symbolic CLI paths
are never replaced. A later bootstrap installation retains the former active
release for offline rollback and removes older inactive releases.

### Install under a custom prefix

`--prefix PATH` puts the CLI links in `PATH/bin` and releases in
`PATH/share/selfishell`; `update`, `rollback`, and `uninstall --purge` follow
the running CLI's location. The prefix moves only the CLI: configuration,
state, and tools keep their XDG and `~/.local` locations, and the managed Zsh
configuration prepends `~/.local/bin`, not the custom bin directory. Add that
directory to `PATH` in `~/.zshrc`, outside the Selfishell block, so new shells
and update notices find `selfishell`:

```sh
export PATH="/opt/selfishell/bin:$PATH"
```

### Install configuration without network access

For configuration-only installation after the CLI is provisioned:

```sh
selfishell install --skip-packages --yes
```

`--skip-packages` applies managed configuration without installing packages or
tools. See [update modes](UPDATES.md#update-modes) for its effect on updates.

## Zsh integration

`~/.zshrc` is user-owned. Its Selfishell block sources the managed platform
entrypoint; personal aliases, exports, PATH entries, and functions belong
outside that block.

The `~/.zprofile` block runs `mise activate zsh --shims` when mise is
available, allowing login environments and IDEs such as VS Code to resolve
mise-managed tools. Interactive Zsh keeps using normal mise activation from the
managed `.zshrc` configuration. Untouched blocks are upgraded automatically
with new releases; see
[Modified Managed File](TROUBLESHOOTING.md#modified-managed-file) for what
happens if you edit inside one.

The `~/.zshenv` block sets `skip_global_compinit=1` so Ubuntu's system-wide Zsh
configuration does not initialize `compinit` before Selfishell's own. It also
runs `bindkey -e` in interactive shells, before the system `zshrc` binds keys.
Otherwise Zsh selects vi mode when it inherits an `EDITOR` or `VISUAL`
containing `vi`, as in shells started under tmux, Herdr, or Neovim. To use vi
mode, add `bindkey -v` to `~/.zshrc`.

File searches in `fzf`, Ctrl-T, and Alt-C include hidden paths but do not
follow directory symlinks. This avoids searching the same Desktop or Documents
through macOS app container links. Ctrl-T includes files and directories;
Alt-C lists directories only. The default exclusions remain `.git,node_modules`;
`Library` is not excluded.

To follow links, set the relevant variable in your `~/.zshrc`, outside the
Selfishell block: `FZF_DEFAULT_OPTS` for plain `fzf`, `FZF_CTRL_T_OPTS` for
Ctrl-T, or `FZF_ALT_C_OPTS` for Alt-C. For example:

```zsh
export FZF_CTRL_T_OPTS="--walker=file,dir,follow,hidden --preview 'head -50 {}'"
```

Existing options take precedence over Selfishell's defaults. Custom
`FZF_CTRL_T_COMMAND`, `FZF_ALT_C_COMMAND`, and `FZF_DEFAULT_COMMAND` values are
preserved; their commands determine which paths are searched.

## Neovim customization

For personal debug configuration, add
`~/.config/nvim/lua/plugins/dap_user.lua`, honoring `XDG_CONFIG_HOME` if set.
This file is user-owned: Selfishell never creates, replaces or removes it.
After uninstall removes the Neovim link, it remains under
`~/.config/selfishell/nvim/lua/plugins/`. Project `.vscode/launch.json` files
also remain user-owned. See [Debugging in Neovim](DEBUGGING.md) for setup,
function keys and an override example.

## Ghostty on macOS

Ghostty has a separate saved installation choice. On macOS, the first
`selfishell install` asks whether to install it and manage its configuration.
If Ghostty is already present on PATH or in the system or
user Applications directory, the prompt offers configuration only and the app
is preserved. Ghostty is the recommended terminal, so pressing Enter
accepts; `--yes` also accepts, and a non-interactive run without `--yes`
declines. The answer is saved in
`${XDG_STATE_HOME:-$HOME/.local/state}/selfishell/ghostty` and reused by later
`install` and `update` runs without asking again. To add Ghostty after
declining it, run `selfishell install --ghostty`. To turn it off,
`selfishell uninstall` clears the saved choice, and the next
`selfishell install` asks again. Uninstall leaves the Ghostty app installed.

### Ghostty customization

On macOS, Selfishell manages two Ghostty paths and recognizes an optional third
path for personal overrides:

```text
Selfishell-managed:
  ${XDG_CONFIG_HOME:-$HOME/.config}/selfishell/ghostty/config.ghostty

User-owned entrypoint with a Selfishell-managed block:
  ${XDG_CONFIG_HOME:-$HOME/.config}/ghostty/config.ghostty

Optional, fully user-owned override:
  ${XDG_CONFIG_HOME:-$HOME/.config}/ghostty/user.ghostty
```

The entrypoint contains a marked Selfishell block that includes the managed
defaults and then an optional `user.ghostty`; do not edit inside that block
directly. Write personal settings to `user.ghostty` instead:

```sh
${EDITOR:-vim} "${XDG_CONFIG_HOME:-$HOME/.config}/ghostty/user.ghostty"
```

`user.ghostty` loads after the Selfishell defaults, so any key you set there
wins over the corresponding default. Ghostty applies included files after the
file that includes them, so a setting already in `config.ghostty` loses to the
Selfishell default for the same key or keybind trigger. `selfishell install`
lists such settings; move them to `user.ghostty` to keep them. Repeatable font
settings such as `font-family` combine with the defaults and are not listed.
`user.ghostty` is entirely yours: Selfishell never creates, modifies,
checksums, or deletes it, and its absence is normal — Ghostty simply has no
overrides applied.

## Windows Terminal on WSL

When Windows Terminal is installed and WSL Windows interoperability is enabled,
the first installation asks whether to apply Selfishell's font and Dark+ to the
existing profile for the current WSL distribution, and install the font if missing.
Enter and `--yes` accept. The saved answer is reused on later installations and
tools updates. To enable it after declining:

```sh
selfishell install --windows-terminal
```

The choice, Windows local application-data path, distribution, settings path and
profile GUID are saved in
`${XDG_STATE_HOME:-$HOME/.local/state}/selfishell/windows-terminal.json`.
The fragment's path and checksum are recorded in `windows-terminal-fragment.json`
in the same directory.

### Profile selection

Selfishell identifies the distribution from `WSL_DISTRO_NAME`, then matches its
Windows Terminal profile by GUID. Both legacy `Windows.Terminal.Wsl` profiles
and modern `Microsoft.WSL` fragment profiles are supported, including renamed
display names. If several visible candidates exist, the current `WT_PROFILE_ID`
can identify the target; otherwise setup reports the ambiguity and skips this
integration. Missing profiles are never created. Stable, Preview, and unpackaged
settings locations are checked; multiple indistinguishable candidates are skipped.
If the saved profile disappears, for example after the distribution is
re-imported, installs and updates find the current profile and move the fragment
to it. A distribution cloned under another name with `wsl --export` and
`wsl --import` leaves the original's fragment alone; run `selfishell install` in
the clone to set it up there. Clones are recognized by `WSL_DISTRO_NAME`, which
a shell reached through SSH may lack, so run Selfishell from a WSL shell started
on Windows.

### Font and theme

Selfishell does not edit `settings.json`. It adds a small Windows Terminal
[JSON fragment](https://learn.microsoft.com/en-us/windows/terminal/json-fragment-extensions)
that sets the selected profile's font to JetBrainsMonoNL Nerd Font Mono and its
color scheme to Windows Terminal's built-in `Dark+`. Profile names, launch
commands, other profiles, the default profile, and all settings are preserved.
A font or color scheme you set in Windows Terminal, on the profile or under
Defaults, takes precedence over the fragment. Setup and `status` name such a
value; remove it in Windows Terminal to use Selfishell's font and theme. A
scheme chosen only for light mode applies only there and is not reported.
Restart Windows Terminal after setup. On the first font installation, an
already-open Terminal may briefly warn that it cannot find the font. Let setup
finish, then close all Terminal windows and reopen your existing WSL profile.
See [the font warning guidance](TROUBLESHOOTING.md#windows-terminal-cannot-find-the-font)
if the warning remains.

### Font installation and removal

If the font family is already available to Windows, Selfishell preserves it.
Otherwise it installs four pinned, SHA-256-verified Nerd Fonts 3.4.0 TTF files
(regular, bold, italic, bold italic) under Windows
`%LOCALAPPDATA%/Microsoft/Windows/Fonts/Selfishell/<version>` and registers them for the
current Windows user. Font installation is optional; failures warn and leave
shell setup usable. `--skip-packages` applies the font and theme without downloading or
registering fonts; install the font yourself or rerun without that flag.

Without Windows Terminal or Windows interoperability, normal WSL installation
continues without this integration. An explicit `--windows-terminal` instead
reports the missing prerequisite. A missing or ambiguous profile instead skips
the integration with an explanation. Automatic font installation and the settings
apply to Windows Terminal; VS Code's terminal font remains a separate setting.

The fragment is stored under Windows `%LOCALAPPDATA%/Microsoft/Windows
Terminal/Fragments/Selfishell` and checksummed. If you edit it, updates ask
before overwriting it; `--yes` and non-interactive updates keep your version and
report a conflict. Uninstall removes an unchanged fragment and clears the saved
choice. Fonts remain installed, like other packages. Font updates use a new
version directory and change only an ownership-checked Selfishell registration;
older payloads are retained so loaded fonts never need to be replaced. Restart
Windows Terminal after a font update; other Windows sessions may need sign-out
to release their old font cache. The integration does not provide native Windows
shell support.

## Other terminals

Selfishell can configure Ghostty on macOS and Windows Terminal from WSL.
In other terminals, such as iTerm2 and Terminal.app, the shell and Neovim need
the following:

- Nerd Font (required in every terminal): the prompt's read-only marker and
  Neovim's completion, LSP symbol pickers, statusline, and Markdown preview use
  Nerd Font icons, which show as boxes without one. Use JetBrainsMonoNL Nerd
  Font Mono; it matches Ghostty's built-in font with ligatures off, and
  JetBrainsMono Nerd Font Mono keeps them.
  - macOS: Selfishell installs it. Ghostty needs no font setting; select it in
    other terminals.
  - WSL: the [Windows Terminal setup](#windows-terminal-on-wsl) installs and
    selects it. If declined, the first setup reminds you to install it on
    Windows and select it yourself. Set VS Code's terminal font separately.
  - Ubuntu: install it yourself, since Ubuntu 24.04's Apt has no Nerd Font. The
    first setup in a local desktop session reminds you.
  - SSH: the font of the terminal you connect from is what counts.

  Korean needs no font: terminals fall back to the system's Korean font. In
  iTerm2, leave "Use a different font for non-ASCII text" off, since that font
  would also replace the Nerd Font icons.
- Option as Alt: FZF's Alt-C directory jump and other Alt shortcuts need the
  Option key to send Alt. In iTerm2, set Settings → Profiles → Keys → General
  → Left Option key to Esc+; in Terminal.app, enable Settings → Profiles →
  Keyboard → Use Option as Meta key.
- 24-bit color: Neovim draws its theme in 24-bit color. Terminal.app supports
  it from macOS 26; on earlier macOS versions, use iTerm2 or Ghostty.

For light color schemes, see the minimum contrast note in
[Environment](ENVIRONMENT.md#prompt-and-colors); for copying from Neovim over
SSH, see
[Clipboard over SSH and on WSL](TROUBLESHOOTING.md#clipboard-over-ssh-and-on-wsl).

## Uninstallation

### Restore configuration

Preview removal before changing files:

```sh
selfishell uninstall --restore --dry-run
```

Remove managed configuration and restore backups with:

```sh
selfishell uninstall --restore
```

If a managed file has been modified since installation, Selfishell stops before
removing anything so that it does not overwrite your changes.
If a recorded backup is missing, `--restore` also stops before removal. Return
the backup to the reported path and retry, or omit `--restore` to remove the
managed configuration without restoring backups.

Uninstall checks `configured`, `ghostty`, and `windows-terminal.json` under
`${XDG_STATE_HOME:-$HOME/.local/state}/selfishell`. It reports every path
replaced by a directory, symlink, or other non-regular file and stops before
removing anything. Move those items to a safe location before retrying.
If Selfishell cannot delete a setup file, it stops before purging the CLI.
Fix the reported problem and rerun the same uninstall command.

If restoration is interrupted, rerun `selfishell uninstall --restore` with the
same or a newer CLI. A path already restored is left untouched, including any
subsequent personal edits. Finish this recovery before installing again. A
backup whose destination is occupied is preserved rather than overwritten.

Without `--restore`, uninstall keeps the
[original backups](#files-selfishell-manages) and prints their paths.

### Restore configuration and purge Selfishell

Add `--purge` to also remove the installed CLI, retained releases, cache, and
configuration state. Backups of managed files you had modified stay in
`${XDG_STATE_HOME:-$HOME/.local/state}/selfishell/backups`:

```sh
selfishell uninstall --restore --purge
```

Both the preview and the actual purge stop before removal if the Selfishell
configuration and state directories overlap each other or the cache or CLI
data directory. This includes nested directories and paths reached through
symlinks. To remove only the managed configuration and restore backups, use
`selfishell uninstall --restore` without `--purge`.

Directly downloaded tools such as mise, and Windows fonts on WSL, stay
installed, so purge also keeps their ownership records in the `dependencies`,
`retained-fonts`, and `pending-fonts` directories under
`${XDG_STATE_HOME:-$HOME/.local/state}/selfishell`. A later installation keeps
managing them: a tool at a recorded path, even one you reinstalled yourself, is
replaced with the approved version. To have Selfishell treat them as external
instead, delete those three directories after purging. A usable tool or font is
then preserved, and Selfishell no longer changes its Windows font registration.

Personal content in `~/.zshrc`, `~/.zprofile`, `~/.zshenv`, and `~/.vimrc` is
preserved; uninstall removes only the intact marked Selfishell blocks. Packages
installed through Apt, Homebrew, or direct tool installers are also preserved.
Purge removes the CLI's `share/selfishell` directory. With the default prefix
and `XDG_DATA_HOME`, that directory also holds the Zsh plugin checkouts, so they
are removed while their ownership records stay, and a later installation clones
them again. Purge does not remove Neovim plugin checkouts.

## Platform notes

- Every terminal needs a Nerd Font; see [Other terminals](#other-terminals)
  for where it comes from on each platform.
- On macOS, restart Ghostty after installation to apply its configuration.
- Optional packages that are unavailable or fail to install are reported
  without stopping required setup; missing required packages stop installation.
