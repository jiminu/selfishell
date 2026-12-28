# Development Environment

Selfishell installs one development environment. `packages.conf` declares
its packages: Zsh, Git, Vim, Starship, Zsh plugins, Neovim, CLI tools, language
runtimes, compiler tooling, and optional terminal fonts on macOS and WSL.

Selfishell installs a pinned mise binary and activates it for interactive Zsh.
Its defaults live under `${XDG_CONFIG_HOME:-$HOME/.config}/selfishell/mise/`,
linked into mise's `conf.d/selfishell.toml`. Project-local `mise.toml` files
can override these defaults.

`config/shared/mise.toml` pins the reviewed versions of Starship, FZF, Zoxide,
Ripgrep, Eza, Bat, jq, Neovim, Tree-sitter CLI, Node.js, Python, uv, GitHub CLI,
and Lazygit on both macOS and Ubuntu. These defaults change through Selfishell
releases; shell startup never updates them.

Mise manages the Starship executable and its version; Selfishell still manages
`starship.toml` and prompt initialization.

See [Installation](INSTALLATION.md) for setup and
[Updates and rollback](UPDATES.md#tools-and-configuration) for synchronization,
required/optional package behavior and cleanup. Copies of tools left from older
package managers are preserved; after mise activation, its pinned versions take
precedence.

Eza and Bat are optional. Terminal setup has separate saved choices; see
[Ghostty on macOS](INSTALLATION.md#ghostty-on-macos) and
[Windows Terminal on WSL](INSTALLATION.md#windows-terminal-on-wsl).

Ctrl or Alt with Left/Right moves the command line by word, and Shift with
Left/Right by character. Windows Terminal and Linux terminals send these keys
as xterm modifier sequences; Ghostty on macOS turns Option arrows into
Alt-b and Alt-f itself.

Interactive Zsh allows `#` comments on pasted commands, opens the current
command line in `$VISUAL`/`$EDITOR` with `Ctrl-X Ctrl-E`, and completes
`selfishell` / `sfs` subcommands and flags with `Tab`. `Ctrl-T` and `Alt-C`
in FZF show file and directory previews (toggle with `Ctrl-/`; Windows
mounts under `/mnt/` on WSL are skipped to keep previews responsive). On
directly attached WSL Windows Terminal sessions, Zsh also reports directory
changes via `OSC 9;9` so duplicate tabs and panes open in the current working
directory.

## Prompt and colors

Directories that are not writable show a red Nerd Font lock icon immediately
after the path.

The right prompt keeps short-lived command results before the more stable
environment context. Node and Java show their major version (`node:26`,
`java:21`). Python uses Starship's built-in module to show its major/minor
version (`py:3.14`) and, when active, the virtualenv (`py:3.14(myenv)`). Generic
`.venv` and `venv` names use their parent directory name. Python appears only
in detected Python directories or with an active virtualenv.
Kubernetes is disabled by default. If enabled, it uses file/folder detection
and includes the namespace when configured (`k8s:dev/payments`).

Colors do not depend on Ghostty. The prompt, FZF, completion previews, and
command-line highlighting use the terminal's own palette, and Neovim switches
between the light and dark VS Code theme to match the background the terminal
reports. The bundled Ghostty configuration uses the dark `Dark+` theme; see
[Ghostty customization](INSTALLATION.md#ghostty-customization) to change it.

Many light palettes draw yellow, green, and cyan too faintly on a white
background. In iTerm2, raise Settings → Profiles → Colors → Minimum contrast,
which adjusts only the colors that need it and keeps their hue, and clear
Brighten bold text, which otherwise draws bold text in the lighter bright
colors. Ghostty's `minimum-contrast` instead turns such colors black or white,
including the dim autosuggestion text, so in Ghostty choose a light theme whose
colors read well.

## Neovim workflow

Selfishell includes a pinned Neovim configuration whose leader key
is `Space`. In Normal mode, press `Space` and pause to open which-key. The popup
shows actions available in the current context; continue typing to narrow the
list. Every Selfishell mapping has a description, so which-key remains aligned
with the installed configuration without a separate shortcut list.

Press `Space o` in Normal mode to open the current file's folder in Finder
on macOS, File Explorer on WSL, or the default file manager on Ubuntu.
In unnamed or special buffers, it opens the current working directory.
Use `Space e` to toggle the file tree inside Neovim.

Press `Space g g` to open Lazygit for repository-wide Git operations, including
staging, commits, and branch management. In a diff, select a removed or
unchanged line and press `Enter` to visit the previous commit that changed it.
You can also run `lazygit` directly
from a terminal. Gitsigns remains available for changes in the current buffer.

The statusline shows outgoing (green `↑2`) and incoming (red `↓4`) commit counts
beside the branch, joined as `↑2↓4` to match Starship and omitting zero counts.
NvimTree adds incoming file badges such as
`↓M` (modified), `↓D` (deleted), and `↓R` (renamed); directories with incoming
changes show `↓`, including additions that do not exist locally yet. Incoming
modifications are yellow, additions/renames green, and deletions red, following
Starship's Git status colors. Local Git
badges remain separate. Both displays compare against the configured upstream
using the last fetched refs; Neovim never fetches automatically. They refresh
when returning to Neovim or its buffers, and within about five seconds while
Neovim is focused but idle. No counts appear without an upstream or on a detached HEAD.
In partial clones, a rename may appear as deletion/addition when the blobs
needed to detect it are not available locally.

Lua, Python, Bash, sh, JSON, YAML, TOML, and Markdown LSP support appears
when a configured server attaches. Neovim's standard LSP mappings remain
available as well, and `grr` (references), `gri` (implementations), and `grt`
(type definitions) open in a preview picker when the attached server supports
them. Completion offers LSP, path, and buffer items: `Tab` and
`Shift-Tab` move through them and `Enter` accepts. Accepting a function adds
its parentheses, a signature window follows the arguments, and `Tab`
completes `:` commands. `Space c a` opens code actions, `Space c f` formats the
buffer when an attached server supports formatting, `F2` (on rename-capable
servers, alongside `Space r n`) renames the symbol under the cursor, and
`Space u h` toggles inlay hints on supporting servers. Diagnostics are marked in
the sign column and underlined. Pause on a marked line for about 250 ms to
see its message at the end of the line, or press `Space d` to open it immediately.
`]d` and `[d` move between diagnostics, `]e` and `[e` move between
errors, and `Ctrl-w d` opens the one under
the cursor in a float. NvimTree underlines files
with errors or warnings, and their parent directories, in the diagnostic color
while keeping the Git name color. Only files a server has analyzed, usually
open ones, are marked.

In Normal mode, `Space f w` searches the word under the cursor (or the Visual
selection), `Space f k` searches keymaps by description, `Space f c` searches
commands, `Space f o` opens recent files, and `Space f u` browses undo
history with diffs. From file, grep, symbol, diagnostic, or Git pickers, press
`Ctrl-Q` to send the selected results (or all results when none are selected) to
the quickfix list, jump between entries with `]q` and `[q`, and press `q` to
close the quickfix window. Matching LSP symbol occurrences highlight
automatically in Normal mode (except in `bigfile` and non-file buffers), and
`]r` / `[r` jump between them on buffers with a supporting server. `Space t t`
toggles a bottom terminal in the current working directory (press `Esc` twice,
then `Ctrl+k` to return to the editor or `q` to hide it while keeping the
shell running).

Files over 1.5 MB, or minified files with very long lines, open with the
`bigfile` filetype shown in the statusline. LSP, Tree-sitter, and the scope
guide stay off for them, while regular syntax highlighting remains.

Selfishell pins eight default LSP servers and synchronizes them through Mason;
see [LSP updates](UPDATES.md#neovim-lsp-servers).

Press `Space l i` to choose an LSP server for the current filetype. The shortcut
runs `:LspInstall` or, for buffers detected as `tf`, `:LspInstall terraform`.
Use `:LspInstall <server>` to install by name or `:Mason` to browse all packages.
Mason automatically enables installed servers for matching files. You manage
servers outside the eight defaults through `:Mason`.

To customize an additional server, add
`~/.config/nvim/after/lsp/<server>.lua` (for example
`after/lsp/rust_analyzer.lua`), returning a config table Neovim's built-in
LSP client merges in (see `:help lsp-config`).

### Debugging

Install the adapter for your language, save your source, then use `F9` to set
a breakpoint and `F5` to start. See [Debugging in Neovim](DEBUGGING.md) for
adapter installation, shortcuts, language-specific setup and personal settings.

### Editor behavior

Press `Space u w` to toggle line wrapping in the current window. In Neovim
0.13 and later, wide Markdown tables wrap within cells in the preview and
keep short columns compact.
Horizontal lines separate rows. Use `j` and `k` to move between rows.
The preview scrolls to show wrapped text, including the last row at the end
of a file. Use `Ctrl+f` and `Ctrl+b` to read a page at a time.
Insert and Visual modes show the source.
Press `Space u m` to toggle Markview for precise cursor placement in the source.
The table uses the narrowest view of the buffer. Markview uses its usual
rendering for nested or irregular tables, when any view has wrapping off, or
when a row and its border would leave fewer than two lines for page overlap.

Neovim 0.13 adds multiple cursors. In Normal mode, press `Q` to toggle a
cursor at the current position. To edit several lines at once, select them
with `V` and a motion, press `Q`, then make your edit. In Normal mode, `Esc`
clears extra cursors and search highlighting. Press `gQ` to restore the cursors.
`Ctrl+l` still moves to the window on the right. To replay a recorded macro,
use `@` and its register name, for example `@a`.

Neovim watches for changes made by other programs and reloads an open file
automatically when the buffer has no unsaved changes.

New splits open to the right and below, four lines of context remain above and
below the cursor when possible, commands that would discard unsaved changes ask
for confirmation, and `:substitute` results preview in a split before they are
applied. The statusline shows the relative path of the current file. `Alt+j` and
`Alt+k` move the current line or Visual selection down and up, and `q` closes
`help` and quickfix windows. Bufferline shows open buffers across the top; use
`[b` and `]b` to move
between them, and `Space b d` to close the current buffer without closing its
editor window.

The minimap shows a code overview on the right. Press `Space u M` in Normal
mode to toggle it.

To resize a split, focus it with `Ctrl+h/j/k/l`, then press `Space w r` in Normal
mode. A hint appears at the bottom: repeat `h` / `l` to move the divider left /
right by five columns, `k` / `j` to move it up / down by two lines, or `=` to
equalize resizable splits. The right / bottom divider is used when available;
at the screen edge, the left / top divider is used instead. For example, `h`
narrows a left sidebar but widens the rightmost editor, and `k` expands a bottom
debug panel upward. `Esc` exits resize mode and restores normal movement keys.
Any other key exits and performs its normal action, so `:` opens the command
line and `Ctrl+h/j/k/l` switches windows immediately.
This also works in nvim-tree and debug panels, using keys that travel through
ordinary terminal and SSH connections. To set an exact width, use
`:vertical resize 40` for 40 columns.

On macOS, entering Normal mode, starting Neovim, or returning to it selects the
last ASCII keyboard layout (such as ABC), so a Korean, Japanese, or Chinese
input method does not swallow Normal mode commands. Insert mode keeps that
layout; switch back with your usual input source key. Over SSH, the input
source is left alone.

When Neovim is available, `vim` resolves to Neovim while `vi` remains the
system editor. `EDITOR` defaults to `nvim` and `VISUAL` defaults to `EDITOR`,
so external programs such as Lazygit also use Neovim. Existing nonempty values
are preserved; an application's explicit editor setting takes precedence.
