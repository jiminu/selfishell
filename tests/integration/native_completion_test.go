package integration_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jiminu/selfishell/internal/pty"
	"github.com/jiminu/selfishell/internal/testutil"
)

const nativeZsh = "/bin/zsh"
const nativePath = "/usr/bin:/bin"

func nativeHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	mustFS(t, os.MkdirAll(home, 0700))
	return home
}
func nativeWrite(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	mustFS(t, os.MkdirAll(filepath.Dir(path), 0700))
	mustFS(t, testutil.WriteFile(path, []byte(body), mode))
}
func nativeRun(t *testing.T, home, code string, env ...string) capture {
	t.Helper()
	result, err := runCommand(home, []string{nativeZsh, "-f", "-c", code, "zsh"}, nil, append([]string{"PATH=" + nativePath, "MISE_DATA_DIR=" + filepath.Join(home, ".local/share/mise"), "ZDOTDIR=", "WSL_DISTRO_NAME="}, env...), 10*time.Second)
	if err != nil || result.Status != 0 {
		t.Fatalf("native zsh: %+v: %v", result, err)
	}
	return result
}
func nativeQuiet(t *testing.T, result capture) {
	t.Helper()
	if len(result.Stdout) != 0 || len(result.Stderr) != 0 {
		t.Fatalf("unexpected output: stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}
}
func nativeCommon() string     { return filepath.Join(repoRoot(), "config/shared/zsh/common.zsh") }
func nativeCompletion() string { return filepath.Join(repoRoot(), "config/shared/zsh/completion.zsh") }

func TestNativeGitCompletionInitializesWithoutPlugins(t *testing.T) {
	t.Parallel()
	home := nativeHome(t)
	r := nativeRun(t, home, `source "$SELFISHELL_SOURCE"; (( $+functions[_git] )) || exit 10; [[ -s "$HOME/.zcompdump" ]] || exit 11`, "SELFISHELL_SOURCE="+nativeCommon())
	nativeQuiet(t, r)
	data, err := os.ReadFile(filepath.Join(home, ".zcompdump"))
	if err != nil || len(data) == 0 {
		t.Fatalf("dump: %v %d bytes", err, len(data))
	}
}

// nativePlugins provisions plugin stubs that log when they are sourced.
func nativePlugins(t *testing.T, home string, names ...string) {
	t.Helper()
	for _, name := range names {
		nativeWrite(t, filepath.Join(home, ".local/share/selfishell/zsh-plugins", name, name+".plugin.zsh"), `[[ -z "$SELFISHELL_TEST_PLUGIN_LOG" ]] || print -r -- `+name+` >>"$SELFISHELL_TEST_PLUGIN_LOG"`+"\n", 0600)
	}
}

func TestNativePluginStartup(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, want string }{
		{"absent", ""}, {"marker_missing", ""}, {"provisioned", "fzf-tab\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := nativeHome(t)
			root := filepath.Dir(home)
			plugins := filepath.Join(home, ".local/share/selfishell/zsh-plugins")
			names := []string{"zsh-completions", "fzf-tab", "zsh-autosuggestions", "fast-syntax-highlighting"}
			switch tc.name {
			case "marker_missing":
				for _, name := range names {
					mustFS(t, os.MkdirAll(filepath.Join(plugins, name, ".git"), 0700))
				}
			case "provisioned":
				nativePlugins(t, home, names...)
				nativeWrite(t, filepath.Join(plugins, "zsh-completions/src/_selfishell_completion_probe"), "#compdef selfishell-completion-probe\n", 0600)
			}
			fakeBin := filepath.Join(root, "bin")
			nativeWrite(t, filepath.Join(fakeBin, "fzf"), "#!/bin/sh\nprintf ':\\n'\n", 0700)
			log := filepath.Join(root, "plugin-log")
			// The deferred pair only loads once zle waits for input, which never
			// happens here; compinit must already see the completions src dir.
			r := nativeRun(t, home, `source "$SELFISHELL_SOURCE"; print -r -- "probe=${_comps[selfishell-completion-probe]} first=${fpath[1]}"`, "PATH="+fakeBin+":"+nativePath, "SELFISHELL_SOURCE="+nativeCommon(), "SELFISHELL_TEST_PLUGIN_LOG="+log)
			got, src := string(r.Stdout), filepath.Join(plugins, "zsh-completions/src")
			if len(r.Stderr) != 0 || tc.name == "provisioned" && got != "probe=_selfishell_completion_probe first="+src+"\n" ||
				tc.name != "provisioned" && (!strings.HasPrefix(got, "probe= ") || strings.Contains(got, plugins)) {
				t.Fatalf("startup: stdout=%q stderr=%q", got, r.Stderr)
			}
			data, err := os.ReadFile(log)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if string(data) != tc.want {
				t.Fatalf("sourced plugins: got %q want %q", data, tc.want)
			}
		})
	}
}

func nativeCopyCompletionFunctions(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, "completion-functions")
	mustFS(t, os.MkdirAll(dir, 0700))
	r := nativeRun(t, home, `for name in compinit compaudit compdump compinstall _git; do files=(${^fpath}/$name(N)); (( ${#files} )) || exit 12; command cp "$files[1]" "$SELFISHELL_FUNCTIONS/$name" || exit 13; done`, "SELFISHELL_FUNCTIONS="+dir)
	nativeQuiet(t, r)
	return dir
}
func nativeAuditCount(t *testing.T, home, functions string) int {
	t.Helper()
	r, err := runCommand(home, []string{nativeZsh, "-f", "-i", "-c", `fpath=("$SELFISHELL_FUNCTIONS"); _compdir=""; _selfishell_command_path() { return 1; }; zmodload zsh/zprof; source "$SELFISHELL_SOURCE"; zprof`, "zsh"}, nil, []string{"PATH=" + filepath.Join(home, "bin"), "ZDOTDIR=" + home, "SELFISHELL_FUNCTIONS=" + functions, "SELFISHELL_SOURCE=" + nativeCompletion()}, 10*time.Second)
	if err != nil || r.Status != 0 || len(r.Stderr) != 0 {
		t.Fatalf("audit probe: %+v %v", r, err)
	}
	return strings.Count(string(r.Stdout), "compaudit")
}
func nativeOldTime(t *testing.T, path string) {
	t.Helper()
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	mustFS(t, os.Chtimes(path, old, old))
}
func nativeMarker(t *testing.T, home, kind string) func() {
	t.Helper()
	root := filepath.Dir(home)
	marker := filepath.Join(home, ".zcompdump.audit")
	target := filepath.Join(root, "marker-target")
	missing := filepath.Join(root, "missing-target")
	mustFS(t, os.RemoveAll(marker))
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	switch kind {
	case "file":
		nativeWrite(t, marker, "personal data\n", 0600)
	case "symlink", "empty-symlink":
		body := "personal data\n"
		if kind == "empty-symlink" {
			body = ""
		}
		nativeWrite(t, target, body, 0600)
		mustFS(t, os.Symlink(target, marker))
		mustFS(t, os.Chtimes(target, old, old))
	case "dangling":
		mustFS(t, os.Symlink(missing, marker))
	case "directory":
		mustFS(t, os.Mkdir(marker, 0700))
		nativeWrite(t, filepath.Join(marker, "personal"), "personal data\n", 0600)
	}
	if kind == "file" || kind == "directory" {
		mustFS(t, os.Chtimes(marker, old, old))
	}
	before := mustSnapshot(t, marker)
	var targetBefore []byte
	if kind == "symlink" || kind == "empty-symlink" {
		targetBefore = mustSnapshot(t, target)
	}
	return func() {
		after := mustSnapshot(t, marker)
		if !bytes.Equal(before, after) {
			t.Fatalf("foreign %s marker changed: before %s after %s", kind, before, after)
		}
		if kind != "dangling" {
			p := marker
			if kind == "symlink" || kind == "empty-symlink" {
				p = target
			}
			info, err := os.Stat(p)
			if err != nil || !info.ModTime().Equal(old) {
				t.Fatalf("foreign %s mtime changed: %v %v", kind, info, err)
			}
			if targetBefore != nil && !bytes.Equal(targetBefore, mustSnapshot(t, target)) {
				t.Fatalf("foreign %s target changed", kind)
			}
		} else if _, err := os.Lstat(missing); !os.IsNotExist(err) {
			t.Fatalf("dangling marker target created: %v", err)
		}
	}
}
func TestNativeCompletionAudit(t *testing.T) {
	t.Parallel()
	home := nativeHome(t)
	functions := nativeCopyCompletionFunctions(t, home)
	bin := filepath.Join(home, "bin")
	mustFS(t, os.Mkdir(bin, 0700))
	for name, target := range map[string]string{"mv": "/bin/mv", "rm": "/bin/rm", "touch": "/usr/bin/touch"} {
		mustFS(t, os.Symlink(target, filepath.Join(bin, name)))
	}
	nativeAuditCount(t, home, functions)
	if got := nativeAuditCount(t, home, functions); got != 0 {
		t.Fatalf("fresh dump audited: %d", got)
	}
	for _, p := range []string{".zcompdump", ".zcompdump.audit"} {
		nativeOldTime(t, filepath.Join(home, p))
	}
	if got := nativeAuditCount(t, home, functions); got == 0 {
		t.Fatal("stale dump not audited")
	}
	if got := nativeAuditCount(t, home, functions); got != 0 {
		t.Fatalf("daily audit repeated: %d", got)
	}
	for _, p := range []string{".zcompdump", ".zcompdump.zwc"} {
		nativeOldTime(t, filepath.Join(home, p))
	}
	nativeWrite(t, filepath.Join(functions, "_zzselfishell"), "#compdef zzselfishell\n", 0600)
	if got := nativeAuditCount(t, home, functions); got == 0 {
		t.Fatal("new completion did not rebuild")
	}
	dump, err := os.ReadFile(filepath.Join(home, ".zcompdump"))
	if err != nil || !bytes.Contains(dump, []byte("_zzselfishell")) {
		t.Fatalf("rebuilt dump: %v %q", err, dump)
	}
	if got := nativeAuditCount(t, home, functions); got != 0 {
		t.Fatalf("unchanged completion rebuilt: %d", got)
	}
	for _, kind := range []string{"file", "symlink", "empty-symlink", "dangling", "directory"} {
		t.Run(kind, func(t *testing.T) {
			check := nativeMarker(t, home, kind)
			mustFS(t, os.Remove(filepath.Join(home, ".zcompdump")))
			nativeAuditCount(t, home, functions)
			check()
			if got := nativeAuditCount(t, home, functions); got == 0 {
				t.Fatal("foreign marker bypassed audit")
			}
			check()
		})
	}
}

// Terminals restoring several tabs start shells that recompile the dump at once.
// A directory occupying the bytecode path must not receive the compiled file.
func TestNativeConcurrentDumpCompile(t *testing.T) {
	t.Parallel()
	home := nativeHome(t)
	r := nativeRun(t, home, `startup='_selfishell_command_path() { return 1; }; source "$SELFISHELL_SOURCE"'
zsh -fc "$startup"
for i in {1..8}; do
  zsh -fc "repeat 20; do command touch \"\$HOME/.zcompdump\"; $startup; done" &
done
wait
command rm -f "$HOME/.zcompdump.zwc" && command mkdir "$HOME/.zcompdump.zwc" &&
  command touch -t 202001010000 "$HOME/.zcompdump.zwc" || exit 10
zsh -fc "$startup"
leftovers=("$HOME"/.zcompdump.tmp*(DN) "$HOME"/.zcompdump.zwc/*(DN))
(( ! $#leftovers )) || print -rl -- $leftovers`, "ZDOTDIR="+home, "SELFISHELL_SOURCE="+nativeCompletion())
	nativeQuiet(t, r)
}

func nativeCompletionProbe(t *testing.T, home, dir, mode, compile string) capture {
	t.Helper()
	if mode == "" {
		mode = "-i"
	}
	r, err := runCommand(home, []string{nativeZsh, "-f", mode, "-c", `[[ -z "$SELFISHELL_TEST_COMPLETION_DIR" ]] || fpath=("$SELFISHELL_TEST_COMPLETION_DIR" "${SELFISHELL_TEST_COMPLETION_DIR:h}/secure-completions" $fpath)
if [[ "$SELFISHELL_TEST_FAIL_COMPILE" == compile-failure ]]; then zcompile() { return 1; }; fi
source "$SELFISHELL_SOURCE"
(( ! ${+_comps[selfishell-insecure-probe]} )) || print INSECURE_REGISTERED
(( ! ${+_comps[selfishell-safe-probe]} )) || _selfishell_safe_probe
print STARTUP_COMPLETE`, "zsh"}, nil, []string{"PATH=" + nativePath, "ZDOTDIR=" + home, "SELFISHELL_SOURCE=" + nativeCommon(), "SELFISHELL_TEST_COMPLETION_DIR=" + dir, "SELFISHELL_TEST_FAIL_COMPILE=" + compile}, 10*time.Second)
	if err != nil || r.Status != 0 {
		t.Fatalf("completion startup: %+v %v", r, err)
	}
	return r
}
func nativeAssertCompletionProbe(t *testing.T, r capture, warn bool) {
	t.Helper()
	s := string(r.Stdout) + string(r.Stderr)
	for _, token := range []string{"STARTUP_COMPLETE", "SAFE_COMPLETION"} {
		if !strings.Contains(s, token) {
			t.Fatalf("missing %s: %+v", token, r)
		}
	}
	for _, token := range []string{"INSECURE_REGISTERED", "INSECURE_LOADED"} {
		if strings.Contains(s, token) {
			t.Fatalf("unsafe %s: %+v", token, r)
		}
	}
	if warn && !strings.Contains(s, "insecure completion directories detected") {
		t.Fatalf("missing insecure warning: %+v", r)
	}
}
func TestNativeInsecureCompletionDirectory(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"missing", "noninteractive", "removed", "compile-failure", "expired"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			home := nativeHome(t)
			root := filepath.Dir(home)
			insecure := filepath.Join(root, "insecure-completions")
			secure := filepath.Join(root, "secure-completions")
			mustFS(t, os.MkdirAll(insecure, 0777))
			mustFS(t, os.Chmod(insecure, 0777))
			mustFS(t, os.Mkdir(secure, 0755))
			nativeWrite(t, filepath.Join(insecure, "_selfishell_insecure_probe"), "#compdef selfishell-insecure-probe\n", 0600)
			nativeWrite(t, filepath.Join(secure, "_selfishell_safe_probe"), "#compdef selfishell-safe-probe\nprint SAFE_COMPLETION\n", 0600)
			nativeWrite(t, filepath.Join(insecure, "_selfishell_safe_probe"), "#compdef selfishell-safe-probe\nprint INSECURE_LOADED\n", 0600)
			switch scenario {
			case "noninteractive":
				nativeCompletionProbe(t, home, insecure, "+i", "")
				for _, name := range []string{"_added_one", "_added_two"} {
					nativeWrite(t, filepath.Join(secure, name), "", 0600)
				}
			case "removed", "compile-failure":
				nativeCompletionProbe(t, home, insecure, "", "")
				nativeWrite(t, filepath.Join(home, ".zcompdump.audit"), "", 0600)
				mustFS(t, os.Remove(filepath.Join(home, ".zcompdump")))
			case "expired":
				nativeCompletionProbe(t, home, insecure, "", "")
				nativeWrite(t, filepath.Join(home, ".zcompdump.audit"), "", 0600)
				nativeOldTime(t, filepath.Join(home, ".zcompdump.audit"))
			}
			nativeAssertCompletionProbe(t, nativeCompletionProbe(t, home, insecure, "", scenario), true)
			nativeAssertCompletionProbe(t, nativeCompletionProbe(t, home, insecure, "", ""), false)
		})
	}
}
func TestNativeMacOSInitializesHomebrewAlreadyOnPath(t *testing.T) {
	t.Parallel()
	home := nativeHome(t)
	prefix := filepath.Join(filepath.Dir(home), "brew prefix")
	bin := filepath.Join(prefix, "bin")
	nativeWrite(t, filepath.Join(bin, "brew"), `#!/bin/sh
[ "$*" = 'shellenv zsh' ] || exit 1
printf 'export HOMEBREW_PREFIX="%s"\n' "$SELFISHELL_TEST_BREW_PREFIX"
printf 'path=("%s/bin" "%s/sbin" $path)\n' "$SELFISHELL_TEST_BREW_PREFIX" "$SELFISHELL_TEST_BREW_PREFIX"
printf 'fpath[1,0]="%s/share/zsh/site-functions"\n' "$SELFISHELL_TEST_BREW_PREFIX"
`, 0700)
	nativeWrite(t, filepath.Join(bin, "git"), "#!/bin/sh\nexit 0\n", 0700)
	nativeWrite(t, filepath.Join(home, ".config/selfishell/zsh/common.zsh"), ":\n", 0600)
	r := nativeRun(t, home, `source "$SELFISHELL_SOURCE"; source "$SELFISHELL_SOURCE"; print -rl -- "$HOMEBREW_PREFIX" "$(command -v git)" "$path[1]" "$path[2]"; unique_path=("${(@u)path}"); (( ${#path} == ${#unique_path} )) || exit 21; unique_fpath=("${(@u)fpath}"); (( ${#fpath} == ${#unique_fpath} )) || exit 22`,
		"PATH="+nativePath+":"+bin, "HOMEBREW_PREFIX=", "SELFISHELL_TEST_BREW_PREFIX="+prefix,
		"SELFISHELL_SOURCE="+filepath.Join(repoRoot(), "config/macos/zshrc"))
	want := prefix + "\n" + filepath.Join(bin, "git") + "\n" + home + "/.local/bin\n" + home + "/.rd/bin\n"
	if string(r.Stdout) != want || len(r.Stderr) != 0 {
		t.Fatalf("Homebrew initialization: want %q got %+v", want, r)
	}
}
func TestNativeWSLDeferredPathPreservesMiseSnapshot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, setup, check string
	}{
		{"unchanged", `export __MISE_ZSH_ACTIVATE_PATH="$PATH"`, `[[ "$__MISE_ZSH_ACTIVATE_PATH" == "$PATH" ]]`},
		{"changed_after_activation", `export __MISE_ZSH_ACTIVATE_PATH="$PATH"; path=("$HOME/custom/bin" $path)`, `[[ "$__MISE_ZSH_ACTIVATE_PATH" == "$HOME/.local/bin:$HOME/.rd/bin:/usr/bin:/bin" ]]`},
		{"without_snapshot", `:`, `(( ! ${+__MISE_ZSH_ACTIVATE_PATH} ))`},
		{"deferred_during_startup", `[[ ${path[(I)/mnt/[a-zA-Z]/*]} -eq 0 ]] || return 1; SELFISHELL_TEST_INITIALIZED=1`, `[[ "$SELFISHELL_TEST_INITIALIZED" == 1 && "${(j.:.)path}" == "$HOME/.local/bin:$HOME/.rd/bin:/usr/bin:/bin:/mnt/c/Windows" ]]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := nativeHome(t)
			nativeWrite(t, filepath.Join(home, ".config/selfishell/zsh/common.zsh"), tc.setup+"\n", 0600)
			r := nativeRun(t, home, `source "$SELFISHELL_SOURCE"; [[ "$path[-1]" == /mnt/c/Windows ]] || exit 10; `+tc.check+` || exit 11`,
				"PATH=/usr/bin:/mnt/c/Windows:/bin", "WSL_DISTRO_NAME=Ubuntu-24.04", "SELFISHELL_SOURCE="+filepath.Join(repoRoot(), "config/ubuntu/zshrc"))
			nativeQuiet(t, r)
		})
	}
}

func TestNativeCommandLookupPathSemantics(t *testing.T) {
	t.Parallel()
	home := nativeHome(t)
	root := filepath.Dir(home)
	work := filepath.Join(root, "work")
	bin := filepath.Join(root, "bin")
	rel := filepath.Join(root, "relative-bin")
	for _, p := range []string{filepath.Join(work, "cwd-probe"), filepath.Join(bin, "path-probe"), filepath.Join(rel, "relative-probe")} {
		nativeWrite(t, p, "#!/bin/sh\nexit 0\n", 0700)
	}
	r := nativeRun(t, home, `source "$SELFISHELL_SOURCE"; cd "$SELFISHELL_WORK" || exit 14; path=("" ../relative-bin "$SELFISHELL_BIN" /usr/bin /bin); print -l -r -- "current=$(_selfishell_command_path cwd-probe)" "relative=$(_selfishell_command_path relative-probe)" "path=$(_selfishell_command_path path-probe)"; if _selfishell_command_path missing-probe >/dev/null; then print missing=found; else print missing=absent; fi`, "SELFISHELL_SOURCE="+nativeCommon(), "SELFISHELL_WORK="+work, "SELFISHELL_BIN="+bin)
	want := fmt.Sprintf("current=cwd-probe\nrelative=../relative-bin/relative-probe\npath=%s/path-probe\nmissing=absent\n", bin)
	if string(r.Stdout) != want || len(r.Stderr) != 0 {
		t.Fatalf("lookup: want %q got %+v", want, r)
	}
}

func TestNativeSelfishellCompletion(t *testing.T) {
	t.Parallel()
	home := nativeHome(t)
	r := nativeRun(t, home, `source "$SELFISHELL_SOURCE"; print -rl -- "selfishell=${_comps[selfishell]}" "sfs=${_comps[sfs]}" "fn=${+functions[_selfishell]}"`, "SELFISHELL_SOURCE="+nativeCommon())
	if string(r.Stdout) != "selfishell=_selfishell\nsfs=_selfishell\nfn=1\n" || len(r.Stderr) != 0 {
		t.Fatalf("selfishell completion registration: %+v", r)
	}
	completionBody := nativeRead(t, nativeCompletion())
	for _, token := range []string{
		"install:", "status:", "uninstall:", "update:", "rollback:", "version:", "help:",
		"--skip-packages", "--ghostty", "--windows-terminal", "--dry-run", "--yes",
		"--verbose", "--restore", "--purge", "--cli-only", "--tools-only", "--version", "--available",
	} {
		if !strings.Contains(completionBody, token) {
			t.Fatalf("completion.zsh missing public token %q", token)
		}
	}
	for _, hidden := range []string{"doctor", "--continue-after-cli-update"} {
		if strings.Contains(completionBody, hidden) {
			t.Fatalf("completion.zsh exposed internal token %q", hidden)
		}
	}

	// Verify real Zsh Tab completions and mutual exclusions in a PTY.
	root := filepath.Dir(home)
	compLog := filepath.Join(root, "comp-log")
	nativeWrite(t, filepath.Join(home, ".zshrc"), `source "$SELFISHELL_SOURCE"
_test_capture_buffer() {
  print -r -- "BUF:$BUFFER" >>"$SELFISHELL_TEST_COMP_LOG"
  BUFFER=""
  zle accept-line
}
zle -N _test_capture_buffer
bindkey '^X^P' _test_capture_buffer
`, 0600)
	master, slave, err := pty.Open()
	mustFS(t, err)
	defer master.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, nativeZsh, "--no-globalrcs", "-i")
	cmd.Dir = home
	cmd.Env = withEnv(baseEnv(home, root), "PATH="+nativePath, "ZDOTDIR="+home, "TERM=xterm", "WSL_DISTRO_NAME=",
		"SELFISHELL_UPDATE_NOTICE=0", "SELFISHELL_SOURCE="+nativeCommon(), "SELFISHELL_TEST_COMP_LOG="+compLog)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	mustFS(t, cmd.Start())
	slave.Close()
	var screen bytes.Buffer
	drained := make(chan struct{})
	go func() { io.Copy(&screen, master); close(drained) }()
	done := false
	defer func() {
		if !done {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			cmd.Wait()
		}
	}()
	inputs := "selfishell update --vers\t\x18\x10" +
		"selfishell update --cli-only --vers\t\x18\x10" +
		"selfishell update --tools-only --vers\t\x18\x10" +
		"selfishell update --tools-only --cli\t\x18\x10" +
		"sfs stat\t\x18\x10" +
		"exit\n"
	_, err = master.Write([]byte(inputs))
	mustFS(t, err)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("completion pty exit: %v", err)
	}
	done = true
	master.Close()
	<-drained
	got := nativeRead(t, compLog)
	want := strings.Join([]string{
		"BUF:selfishell update --version ",
		"BUF:selfishell update --cli-only --version ",
		"BUF:selfishell update --tools-only --vers",
		"BUF:selfishell update --tools-only --cli",
		"BUF:sfs status ",
	}, "\n") + "\n"
	if got != want {
		t.Fatalf("PTY completion output:\ngot:\n%s\nwant:\n%s\nscreen:\n%s", got, want, screen.String())
	}
}
