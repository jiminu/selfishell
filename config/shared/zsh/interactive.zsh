source "$SELFISHELL_COMMON_DIR/aliases.zsh"

setopt INTERACTIVE_COMMENTS

autoload -Uz edit-command-line
(( $+widgets[edit-command-line] )) || zle -N edit-command-line

# Windows Terminal and Linux terminals send Ctrl, Alt and Shift arrows as
# xterm sequences that zle leaves unbound, so it inserts their tail (";5C").
# Ghostty on macOS already turns Option arrows into Alt-b and Alt-f.
for _selfishell_keymap in emacs viins; do
  bindkey -M "$_selfishell_keymap" '^X^E' edit-command-line \
    '^[[1;5D' backward-word '^[[1;5C' forward-word \
    '^[[1;3D' backward-word '^[[1;3C' forward-word \
    '^[[1;2D' backward-char '^[[1;2C' forward-char
done
unset _selfishell_keymap

# Shell tools configure key bindings before interactive plugins load.
SELFISHELL_CACHE_DIR="${XDG_CACHE_HOME:-$HOME/.cache}/selfishell"

# Compare executable identity, not cache age: rollbacks can restore an older
# mtime. Keep the key in the cache itself so it activates with the validated code.
# The generators below consume the key set by this check, without another stat.
# Extra arguments are input files whose identity joins the key; a missing one
# keys as "absent".
_selfishell_zsh_cache_current() {
  local target="$1" binary="${2:A}" header input
  local -A info
  _selfishell_zsh_cache_key=""
  zmodload -F zsh/stat b:zstat 2>/dev/null || return 1
  zstat -H info -- "$binary" 2>/dev/null || return 1
  _selfishell_zsh_cache_key="# selfishell-tool ${(q)binary} $info[device] $info[inode] $info[size] $info[mtime] $info[ctime]"
  for input in "${@[3,-1]}"; do
    input="${input:A}"
    if zstat -H info -- "$input" 2>/dev/null; then
      _selfishell_zsh_cache_key+=" ${(q)input} $info[device] $info[inode] $info[size] $info[mtime] $info[ctime]"
    else
      _selfishell_zsh_cache_key+=" ${(q)input} absent"
    fi
  done
  [[ -s "$target" ]] && IFS= read -r header <"$target" &&
    [[ "$header" == "$_selfishell_zsh_cache_key" ]]
}

# Validate before atomic activation so interrupted generation cannot leave a
# partial cache that subsequent startups would source.
_selfishell_generate_zsh_cache() {
  local target="$1"
  shift
  local temporary="${target}.tmp.$$.$RANDOM"

  command mkdir -p "${target:h}" 2>/dev/null || return 1

  "$@" >|"$temporary" 2>/dev/null || {
    command rm -f "$temporary"
    return 1
  }
  [[ -s "$temporary" ]] || {
    command rm -f "$temporary"
    return 1
  }
  command zsh -n "$temporary" >/dev/null 2>&1 || {
    command rm -f "$temporary"
    return 1
  }
  local init="$(<"$temporary")"
  print -r -- "${_selfishell_zsh_cache_key:-}"$'\n'"$init" >|"$temporary" || {
    command rm -f "$temporary"
    return 1
  }
  command mv -f "$temporary" "$target" || {
    command rm -f "$temporary"
    return 1
  }
}

_selfishell_fzf_init() {
  local fzf_init

  if fzf_init="$(fzf --zsh 2>/dev/null)" && [[ -n "$fzf_init" ]]; then
    print -r -- "$fzf_init"
  elif [[ -r /usr/share/doc/fzf/examples/key-bindings.zsh ]]; then
    command cat /usr/share/doc/fzf/examples/key-bindings.zsh
  else
    return 1
  fi
}

_selfishell_generate_fzf_cache() {
  _selfishell_generate_zsh_cache "$1" _selfishell_fzf_init
}

# Starship's init ends by forking itself for PROMPT2 on every startup. The
# continuation prompt depends only on the binary and starship.toml, both in the
# cache key, so fold it in as a literal. Any other init shape is kept as is.
_selfishell_starship_init() {
  local init value prefix='PROMPT2="$(' suffix=' prompt --continuation)"'
  local -a lines
  local -i i match=0 count=0

  init="$(command starship init zsh)" || return 1
  lines=("${(@f)init}")
  for (( i = 1; i <= $#lines; i++ )); do
    [[ "$lines[i]" == "$prefix"*"$suffix" ]] && { match=i; (( ++count )); }
  done
  if (( count == 1 )) && value="$(STARSHIP_SHELL=zsh command starship prompt --continuation)"; then
    lines[match]="PROMPT2=${(q)value}"
    print -r -- "${(F)lines}"
  else
    print -r -- "$init"
  fi
}

if _selfishell_zoxide_bin="$(command -v zoxide)"; then
  _selfishell_zoxide_cache="$SELFISHELL_CACHE_DIR/zoxide-init.zsh"
  if ! _selfishell_zsh_cache_current "$_selfishell_zoxide_cache" "$_selfishell_zoxide_bin"; then
    _selfishell_generate_zsh_cache "$_selfishell_zoxide_cache" zoxide init zsh
  fi
  [[ -s "$_selfishell_zoxide_cache" ]] && source "$_selfishell_zoxide_cache"
  unset _selfishell_zoxide_cache
fi
unset _selfishell_zoxide_bin

if _selfishell_fzf_bin="$(command -v fzf)"; then
  # Scheme 16 keeps fzf to the terminal's own colors, as the prompt does by
  # naming colors. The environment wins, so this is a default, not a policy,
  # and fzf-tab uses its own palette below.
  export FZF_DEFAULT_OPTS="${FZF_DEFAULT_OPTS:---color=16}"

  # Avoid traversing macOS container links back into Desktop and Documents.
  # User options come last; strip our prefix so re-sourcing stays idempotent.
  export FZF_DEFAULT_OPTS="--walker=file,hidden ${FZF_DEFAULT_OPTS#'--walker=file,hidden '}"
  _selfishell_fzf_path_preview='p={}; case "$p" in /*) ;; *) p="$PWD/$p" ;; esac; if [ -n "${WSL_DISTRO_NAME:-}" ]; then case "$p" in /mnt/[a-zA-Z]|/mnt/[a-zA-Z]/*) exit 0 ;; esac; fi; if [ -d "$p" ]; then if command -v eza >/dev/null 2>&1; then eza --tree --level=2 --color=always "$p" 2>/dev/null; else ls -lA "$p" 2>/dev/null; fi | head -n 200; elif [ -f "$p" ]; then if command -v bat >/dev/null 2>&1; then bat --color=always --decorations=always --theme="${BAT_THEME:-ansi}" --style=numbers --line-range=:200 "$p" 2>/dev/null; elif command -v batcat >/dev/null 2>&1; then batcat --color=always --decorations=always --theme="${BAT_THEME:-ansi}" --style=numbers --line-range=:200 "$p" 2>/dev/null; else head -n 200 "$p" 2>/dev/null; fi; fi'
  _selfishell_fzf_ctrl_t_prefix="--walker=file,dir,hidden --bind=ctrl-/:toggle-preview --preview='${_selfishell_fzf_path_preview}'"
  _selfishell_fzf_alt_c_prefix="--walker=dir,hidden --bind=ctrl-/:toggle-preview --preview='${_selfishell_fzf_path_preview}'"
  _selfishell_fzf_ctrl_t_rest="${FZF_CTRL_T_OPTS#"$_selfishell_fzf_ctrl_t_prefix"}"
  _selfishell_fzf_ctrl_t_rest="${_selfishell_fzf_ctrl_t_rest# }"
  export FZF_CTRL_T_OPTS="${_selfishell_fzf_ctrl_t_prefix}${_selfishell_fzf_ctrl_t_rest:+ $_selfishell_fzf_ctrl_t_rest}"
  _selfishell_fzf_alt_c_rest="${FZF_ALT_C_OPTS#"$_selfishell_fzf_alt_c_prefix"}"
  _selfishell_fzf_alt_c_rest="${_selfishell_fzf_alt_c_rest# }"
  export FZF_ALT_C_OPTS="${_selfishell_fzf_alt_c_prefix}${_selfishell_fzf_alt_c_rest:+ $_selfishell_fzf_alt_c_rest}"
  unset _selfishell_fzf_path_preview _selfishell_fzf_ctrl_t_prefix _selfishell_fzf_alt_c_prefix \
    _selfishell_fzf_ctrl_t_rest _selfishell_fzf_alt_c_rest

  # Sourcing the init again redefines its widgets and drops the wrappers the
  # deferred plugins put on them, so Ctrl-R and Ctrl-T would stop updating
  # suggestions and highlighting. A new fzf takes effect in a new shell.
  if (( ! $+functions[fzf-history-widget] )); then
    _selfishell_fzf_cache="$SELFISHELL_CACHE_DIR/fzf-init.zsh"
    if ! _selfishell_zsh_cache_current "$_selfishell_fzf_cache" "$_selfishell_fzf_bin"; then
      _selfishell_generate_fzf_cache "$_selfishell_fzf_cache"
    fi
    [[ -s "$_selfishell_fzf_cache" ]] && source "$_selfishell_fzf_cache"
    unset _selfishell_fzf_cache
  fi
fi
unset _selfishell_fzf_bin

# fzf-tab wraps the completion widgets, so it loads synchronously after
# compinit (completion.zsh runs first) instead of with the deferred pair below.
if command -v fzf >/dev/null 2>&1 && [[ -r "$SELFISHELL_ZSH_PLUGINS/fzf-tab/fzf-tab.plugin.zsh" ]]; then
  # Reloading the configuration must not wrap the completion widgets again.
  # If fzf's init above ran anyway, it bound Tab again, so take it back.
  if (( $+functions[fzf-tab-complete] && $+functions[enable-fzf-tab] )); then
    enable-fzf-tab
  else
    source "$SELFISHELL_ZSH_PLUGINS/fzf-tab/fzf-tab.plugin.zsh"
  fi

  # Keep previews per-command so they do not run for option flags.

  # fzf-tab blanks FZF_DEFAULT_OPTS, so hand it the palette directly.
  # use-fzf-default-opts would forward the rest of the user's variable, and
  # --with-nth defeats the NUL encoding it uses for candidates.
  zstyle ':fzf-tab:*' fzf-flags --color=16

  zstyle ':completion:*:descriptions' format '[%d]'

  # $realpath is the full path; $word is only the part after the common
  # prefix. Both branches cap output and fall back to coreutils.
  # Piped bat cannot detect the background and assumes dark, so the ansi
  # theme follows the palette instead. BAT_THEME still wins.
  _selfishell_fzf_tab_path_preview='
    p="$realpath"
    case "$p" in
      "" | /*) ;;
      *) p="$PWD/$p" ;;
    esac
    if [[ -n "${WSL_DISTRO_NAME:-}" && ( "$p" == /mnt/[a-zA-Z] || "$p" == /mnt/[a-zA-Z]/* ) ]]; then
      :
    elif [[ -d "$p" ]]; then
      if command -v eza >/dev/null 2>&1; then
        eza --tree --level=2 --color=always "$p" 2>/dev/null
      else
        ls -lA "$p" 2>/dev/null
      fi | head -n 200
    elif [[ -f "$p" ]]; then
      if command -v bat >/dev/null 2>&1; then
        bat --color=always --decorations=always --theme="${BAT_THEME:-ansi}" --style=numbers --line-range=:200 "$p" 2>/dev/null
      elif command -v batcat >/dev/null 2>&1; then
        batcat --color=always --decorations=always --theme="${BAT_THEME:-ansi}" --style=numbers --line-range=:200 "$p" 2>/dev/null
      else
        head -n 200 "$p" 2>/dev/null
      fi
    fi
  '
  zstyle ':fzf-tab:complete:(cd|z|__zoxide_z):*' fzf-preview "$_selfishell_fzf_tab_path_preview"
  zstyle ':fzf-tab:complete:(cat|bat|batcat|less|nano|vim|nvim|view):*' fzf-preview "$_selfishell_fzf_tab_path_preview"
  unset _selfishell_fzf_tab_path_preview

  # _git completes this under `git-switch`. A local branch wins, as in git switch;
  # a bare remote name counts only when one remote has it. Only a resolved hash
  # reaches `git log`, so same-named paths and options never become the preview.
  zstyle ':fzf-tab:complete:git-(switch|checkout):*' fzf-preview '
    if ! ref="$(git show-ref --verify --hash "refs/heads/$word" 2>/dev/null)" &&
      ! ref="$(git rev-parse --verify --quiet --end-of-options "$word^{commit}" 2>/dev/null)"; then
      ref=""
      # for-each-ref treats the word as a glob; branch names cannot contain one.
      if git check-ref-format "refs/heads/$word" >/dev/null 2>&1; then
        ref="$(git for-each-ref --format="%(objectname)" "refs/remotes/*/$word" 2>/dev/null)"
      fi
    fi
    if [[ -n "$ref" && "$ref" != *[![:xdigit:]]* ]]; then
      git log --oneline --decorate --color=always -10 "$ref" -- 2>/dev/null
    fi
  '

  # Preview unstaged changes. Command-line options such as --staged are not parsed.
  zstyle ':fzf-tab:complete:git-(add|restore|diff):*' fzf-preview \
    'git diff --color=always -- "${realpath:-$word}" 2>/dev/null | head -n 200'

  # _git-stash appends its subcommand too, so refs complete under
  # git-stash-<subcommand>; the bare level previews empty. `-p` is explicit
  # so stash.showStat cannot turn the patch back into a diffstat.
  zstyle ':fzf-tab:complete:git-stash-(show|pop|apply|drop|branch):*' fzf-preview \
    'git stash show -p --color=always "$word" 2>/dev/null | head -n 200'

  # Use a ps format shared by BSD and procps; zsh always defines USERNAME.
  zstyle ':completion:*:*:*:*:processes' command "ps -u $USERNAME -o pid,user,comm"
  zstyle ':fzf-tab:complete:(kill|ps):argument-rest' fzf-preview \
    'ps -p "$word" -o pid,user,%cpu,%mem,command 2>/dev/null'
  # zstyle answers with the most specific matching pattern rather than a
  # union, so this context has to repeat the palette the general rule sets.
  zstyle ':fzf-tab:complete:(kill|ps):argument-rest' fzf-flags --color=16 --preview-window=down:4:wrap
fi

# Rebinding ~700 widgets before every prompt cost 6-7 ms; bind once, after
# syntax highlighting wraps them, so suggestions work from the first prompt.
ZSH_AUTOSUGGEST_MANUAL_REBIND=1
# The built-in theme's 256-color entries assume a dark background; the
# plugin only fills unset styles, and a saved fast-theme still wins.
typeset -gA FAST_HIGHLIGHT_STYLES
: ${FAST_HIGHLIGHT_STYLES[variable]:=fg=cyan}
: ${FAST_HIGHLIGHT_STYLES[here-string-text]:=bg=blue}
: ${FAST_HIGHLIGHT_STYLES[here-string-var]:=fg=cyan,bg=blue}
: ${FAST_HIGHLIGHT_STYLES[subtle-bg]:=bg=blue}

# Load these two after the first prompt is drawn. /dev/null is always
# readable, so zle runs the handler once it first waits for input; a precmd
# hook would run before the prompt is printed and delay it.
# Sourcing the configuration again before that prompt must not register a
# second handler: the first one unfunctions the shared handler, and the other
# would keep waking zle on /dev/null and spin the CPU.
if (( ! $+functions[_selfishell_deferred_plugins] )); then
  # A plugin already loaded by an earlier source of this configuration is not
  # sourced again: each load wraps every widget once more and slows typing.
  _selfishell_deferred_plugin_files=()
  (( $+functions[_zsh_autosuggest_start] )) ||
    _selfishell_deferred_plugin_files+=("$SELFISHELL_ZSH_PLUGINS/zsh-autosuggestions/zsh-autosuggestions.plugin.zsh")
  (( $+functions[_zsh_highlight] )) ||
    _selfishell_deferred_plugin_files+=("$SELFISHELL_ZSH_PLUGINS/fast-syntax-highlighting/fast-syntax-highlighting.plugin.zsh")
  _selfishell_deferred_readable=(${^_selfishell_deferred_plugin_files}(N-r))
  _selfishell_deferred_plugins() {
    local _selfishell_fd="$1" _selfishell_file
    zle -F "$_selfishell_fd"
    exec {_selfishell_fd}<&-
    for _selfishell_file in $_selfishell_deferred_plugin_files; do
      [[ -r "$_selfishell_file" ]] && source "$_selfishell_file"
    done
    unset _selfishell_deferred_plugin_files
    (( ! $+functions[_zsh_autosuggest_bind_widgets] )) || _zsh_autosuggest_bind_widgets
    # Highlight and suggest for a line the user already started typing.
    zle -R
    unfunction _selfishell_deferred_plugins
  }
  if (( $#_selfishell_deferred_readable )) && exec {_selfishell_deferred_fd}</dev/null; then
    zle -F "$_selfishell_deferred_fd" _selfishell_deferred_plugins 2>/dev/null || {
      exec {_selfishell_deferred_fd}<&-
      unset _selfishell_deferred_fd
    }
  fi
  if [[ -z "${_selfishell_deferred_fd:-}" ]]; then
    unfunction _selfishell_deferred_plugins
    unset _selfishell_deferred_plugin_files
  fi
  unset _selfishell_deferred_fd _selfishell_deferred_readable
fi

# Sourcing starship's init twice makes its keymap wrapper call itself.
if (( ! $+functions[prompt_starship_precmd] )) && _selfishell_starship_bin="$(command -v starship)"; then
  _selfishell_starship_cache="$SELFISHELL_CACHE_DIR/starship-init.zsh"
  if ! _selfishell_zsh_cache_current "$_selfishell_starship_cache" "$_selfishell_starship_bin" \
    "${STARSHIP_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/starship.toml}"; then
    _selfishell_generate_zsh_cache "$_selfishell_starship_cache" _selfishell_starship_init
  fi
  [[ -s "$_selfishell_starship_cache" ]] && source "$_selfishell_starship_cache"
  unset _selfishell_starship_cache
fi
unset _selfishell_starship_bin

unset SELFISHELL_CACHE_DIR SELFISHELL_ZSH_PLUGINS _selfishell_zsh_cache_key

# Report the Linux CWD to a directly attached Windows Terminal session on WSL
# so duplicate tabs and panes open in the current directory.
if [[ -o interactive && -t 1 && -n "${WSL_DISTRO_NAME:-}" && -n "${WT_SESSION:-}" &&
      -z "${HERDR_ENV:-}${TMUX:-}${NVIM:-}${SSH_TTY:-}${SSH_CONNECTION:-}${GHOSTTY_RESOURCES_DIR:-}" &&
      ( -z "${_SELFISHELL_WT_OSC99_OWNER:-}" || "$_SELFISHELL_WT_OSC99_OWNER" == "$$" ) ]] &&
   command -v wslpath >/dev/null 2>&1; then
  export _SELFISHELL_WT_OSC99_OWNER="$$"
  typeset -g _selfishell_wt_last_pwd
  : ${_selfishell_wt_last_pwd:=}
  _selfishell_wt_osc99() {
    [[ "$PWD" == "$_selfishell_wt_last_pwd" ]] && return 0
    _selfishell_wt_last_pwd="$PWD"
    local win_pwd
    win_pwd="$(wslpath -w "$PWD" 2>/dev/null)" || return 0
    [[ -n "$win_pwd" && "$win_pwd" != *[$'\x00'-$'\x1f\x7f']* ]] || return 0
    printf '\e]9;9;%s\e\\' "$win_pwd"
  }
  autoload -Uz add-zsh-hook
  add-zsh-hook precmd _selfishell_wt_osc99
fi
