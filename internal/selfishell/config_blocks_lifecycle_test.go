package selfishell

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jiminu/selfishell/internal/lifecycle"
	"github.com/jiminu/selfishell/internal/managed"
	"github.com/jiminu/selfishell/internal/process"
	"github.com/jiminu/selfishell/internal/testutil"
)

func blockHome(t *testing.T, env *process.Environment, platform string) (string, string, managed.Paths) {
	t.Helper()
	root := testRelease(t)
	home := t.TempDir()
	isolateHome(env, home)
	for _, key := range []string{"MISE_DATA_DIR", "MISE_STATE_DIR", "MISE_CACHE_DIR", "MISE_CONFIG_DIR"} {
		testutil.SetEnv(env, key, filepath.Join(home, strings.ToLower(key)))
	}
	tools := filepath.Join(home, "tools")
	if err := os.Mkdir(tools, 0700); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{"cksum": "/usr/bin/cksum", "date": "/bin/date"} {
		if err := os.Symlink(source, filepath.Join(tools, name)); err != nil {
			t.Fatal(err)
		}
	}
	testutil.SetEnv(env, "PATH", tools)
	testutil.SetEnv(env, "MISE_GLOBAL_CONFIG_FILE", filepath.Join(home, "mise/global.toml"))
	testutil.SetEnv(env, "MISE_DEFAULT_CONFIG_FILENAME", "")
	testutil.SetEnv(env, "MISE_OVERRIDE_CONFIG_FILENAMES", "")
	testutil.SetEnv(env, "MISE_TRUSTED_CONFIG_PATHS", home)
	testutil.SetEnv(env, "MISE_IGNORED_CONFIG_PATHS", "")
	testutil.SetEnv(env, "MISE_OFFLINE", "1")
	if err := os.Mkdir(filepath.Join(home, "tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	testutil.SetEnv(env, "TMPDIR", filepath.Join(home, "tmp"))
	testutil.SetEnv(env, "SHELL", "/bin/zsh")
	if platform == "macos" {
		testutil.SetEnv(env, "SELFISHELL_TEST_SYSTEM_NAME", "Darwin")
	} else {
		testutil.SetEnv(env, "SELFISHELL_TEST_SYSTEM_NAME", "Linux")
		release := filepath.Join(home, "os-release")
		if err := testutil.WriteFile(release, []byte("ID=ubuntu\n"), 0600); err != nil {
			t.Fatal(err)
		}
		testutil.SetEnv(env, "SELFISHELL_TEST_OS_RELEASE_FILE", release)
		proc := filepath.Join(home, "proc-version")
		blockWrite(t, proc, []byte("Linux fixture\n"))
		testutil.SetEnv(env, "SELFISHELL_TEST_PROC_VERSION_FILE", proc)
	}
	paths, err := managed.UserPaths(env.Get)
	if err != nil {
		t.Fatal(err)
	}
	return root, home, paths
}
func blockRun(t *testing.T, env process.Environment, root string, input string, args ...string) (int, string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	c := CLI{Env: env, Root: root, In: strings.NewReader(input), Out: &out, Err: &stderr}
	code := c.Run(args)
	return code, out.String(), stderr.String()
}
func blockOK(t *testing.T, env process.Environment, root string, args ...string) string {
	t.Helper()
	code, out, stderr := blockRun(t, env, root, "", args...)
	if code != 0 {
		t.Fatalf("%v: %d %s %s", args, code, out, stderr)
	}
	return out
}
func blockRead(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func blockWrite(t *testing.T, path string, b []byte) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		t.Fatal(e)
	}
	if e := testutil.WriteFile(path, b, 0640); e != nil {
		t.Fatal(e)
	}
}
func blockState(t *testing.T, paths managed.Paths, name string) managed.State {
	t.Helper()
	s, e := managed.ReadState(paths.Resources + "/" + name + ".state")
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func blockEqual(t *testing.T, path string, want []byte) {
	t.Helper()
	if got := blockRead(t, path); !bytes.Equal(got, want) {
		t.Fatalf("%s: got %q want %q", path, got, want)
	}
}

func TestManagedBlockAtEOFWithoutNewline(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, name := range []string{"user-zshrc", "user-zprofile", "user-vimrc", "user-ghostty", "user-zshenv"} {
		for _, update := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/update=%t", name, update), func(t *testing.T) {
				t.Parallel()
				env := env
				platform := "macos"
				if name == "user-zshenv" {
					platform = "ubuntu"
				}
				root, _, paths := blockHome(t, &env, platform)
				blockOK(t, env, root, "install", "--skip-packages", "--yes")
				r := failureResource(t, env, root, name)
				content, err := managed.BlockContent(name, paths.Config)
				if err != nil {
					t.Fatal(err)
				}
				personal := []byte("# personal content\n")
				blockWrite(t, r.Target, append(bytes.Clone(personal), bytes.TrimSuffix(content, []byte("\n"))...))
				if update {
					blockOK(t, env, root, "update", "--tools-only", "--skip-packages", "--yes")
				}
				blockOK(t, env, root, "uninstall", "--yes")
				blockEqual(t, r.Target, personal)
			})
		}
	}
}

func TestMissingActiveUserBlockCanBeReinstalledAndUninstalled(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, tc := range []struct {
		name    string
		removed bool
		command []string
	}{
		{"install edited rc", false, []string{"install", "--skip-packages", "--yes"}},
		{"tools update edited rc", false, []string{"update", "--tools-only", "--skip-packages", "--yes"}},
		{"install deleted rc", true, []string{"install", "--skip-packages", "--yes"}},
		{"tools update deleted rc", true, []string{"update", "--tools-only", "--skip-packages", "--yes"}},
		{"uninstall edited rc", false, []string{"uninstall", "--yes"}},
		{"uninstall deleted rc", true, []string{"uninstall", "--yes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, paths := blockHome(t, &env, "macos")
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			target := home + "/.zshrc"
			personal := []byte("alias personal='yes'\n")
			if tc.removed {
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
			} else {
				blockWrite(t, target, personal)
			}
			blockOK(t, env, root, tc.command...)
			if tc.command[0] == "uninstall" {
				if tc.removed {
					if _, err := os.Lstat(target); !os.IsNotExist(err) {
						t.Fatalf("recreated deleted rc: %v", err)
					}
				} else {
					blockEqual(t, target, personal)
				}
				if _, err := os.Lstat(paths.Resources + "/user-zshrc.state"); !os.IsNotExist(err) {
					t.Fatalf("retained state: %v", err)
				}
				return
			}
			data := blockRead(t, target)
			view, err := managed.InspectBlock("user-zshrc", data)
			if err != nil || view.Status != "intact" {
				t.Fatalf("block not restored: %s %v", view.Status, err)
			}
			if !tc.removed && !bytes.Contains(data, personal) {
				t.Fatalf("personal content lost: %q", data)
			}
			if blockState(t, paths, "user-zshrc").Status != "active" {
				t.Fatal("active state not restored")
			}
		})
	}
}

func TestStatusDoesNotBlockOnReplacedUserRCFIFO(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, _ := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	target := home + "/.zshrc"
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(target, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { code, _, _ := blockRun(t, env, root, "", "status"); done <- code }()
	select {
	case code := <-done:
		if code != 1 {
			t.Fatalf("status accepted FIFO: %d", code)
		}
	case <-time.After(2 * time.Second):
		// Release the old implementation's blocking reader before failing.
		fd, err := syscall.Open(target, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err == nil {
			syscall.Close(fd)
		}
		<-done
		t.Fatal("status blocked reading a user rc FIFO")
	}
}

func TestBlockHomeExcludesAmbientMiseAndGlobalConfig(t *testing.T) {
	t.Parallel()
	var env process.Environment
	ambient := t.TempDir()
	bin := filepath.Join(ambient, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(ambient, "mise-invoked")
	global := filepath.Join(ambient, "global.toml")
	blockWrite(t, global, []byte("private sentinel\n"))
	blockWrite(t, filepath.Join(bin, "mise"), []byte("#!/bin/sh\nprintf invoked >\"$MISE_SENTINEL_MARKER\"\ncat \"$MISE_GLOBAL_CONFIG_FILE\" >>\"$MISE_SENTINEL_MARKER\"\n"))
	if err := os.Chmod(filepath.Join(bin, "mise"), 0700); err != nil {
		t.Fatal(err)
	}
	testutil.SetEnv(&env, "PATH", bin+":/usr/bin:/bin")
	testutil.SetEnv(&env, "MISE_GLOBAL_CONFIG_FILE", global)
	testutil.SetEnv(&env, "MISE_SENTINEL_MARKER", marker)
	root, home, _ := blockHome(t, &env, "macos")
	if _, err := (process.Process{Inherit: env}).LookPath("mise"); err == nil {
		t.Fatal("ambient mise remained on fixture PATH")
	}
	if got := env.Get("MISE_GLOBAL_CONFIG_FILE"); got != filepath.Join(home, "mise/global.toml") {
		t.Fatalf("ambient global config remained: %q", got)
	}
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	blockOK(t, env, root, "update", "--tools-only", "--skip-packages", "--yes")
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatalf("ambient mise was invoked: %v", err)
	}
	blockEqual(t, global, []byte("private sentinel\n"))
}

func TestCurrentNeovimSourcesAreDeclaredOnce(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, _, _ := blockHome(t, &env, "macos")
	resources, err := lifecycle.ManagedResources(root, env)
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, r := range resources {
		count[r.Source]++
	}
	base := filepath.Join(root, "config/shared/nvim")
	err = filepath.WalkDir(base, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.IsDir() && count[path] != 1 {
			t.Errorf("current Neovim source %s declared %d times", path, count[path])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
func TestFreshUserBlockPreflightRejectsForeignPaths(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, tc := range []struct{ platform, name, path, kind, diagnostic string }{
		{"macos", "zshrc-link", ".zshrc", "link", "Refusing to modify symbolic link"},
		{"macos", "zprofile-link", ".zprofile", "link", "Refusing to modify symbolic link"},
		{"macos", "vimrc-link", ".vimrc", "link", "Refusing to modify symbolic link"},
		{"ubuntu", "zshenv-link", ".zshenv", "link", "Refusing to modify symbolic link"},
		{"macos", "ghostty-link", ".config/ghostty/config.ghostty", "link", "Refusing to modify symbolic link"},
		{"macos", "ghostty-directory", ".config/ghostty/config.ghostty", "directory", "Refusing to modify non-regular block path"},
		{"macos", "zshrc-malformed", ".zshrc", "malformed", "Cannot manage"},
		{"macos", "zshrc-untracked", ".zshrc", "untracked", "Cannot manage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, paths := blockHome(t, &env, tc.platform)
			target := filepath.Join(home, tc.path)
			if e := os.MkdirAll(filepath.Dir(target), 0700); e != nil {
				t.Fatal(e)
			}
			foreign := filepath.Join(home, "personal-reference")
			switch tc.kind {
			case "link":
				blockWrite(t, foreign, []byte("personal\x00bytes\n"))
				if e := os.Symlink(foreign, target); e != nil {
					t.Fatal(e)
				}
			case "directory":
				if e := os.MkdirAll(target+"/keep", 0700); e != nil {
					t.Fatal(e)
				}
			case "malformed":
				blockWrite(t, target, []byte("# >>> Selfishell initialize >>>\nuser content\n"))
			case "untracked":
				content, e := managed.BlockContent("user-zshrc", paths.Config)
				if e != nil {
					t.Fatal(e)
				}
				blockWrite(t, target, content)
			}
			targetInfo, _ := os.Lstat(target)
			before := []byte(nil)
			if tc.kind != "directory" {
				before = blockRead(t, target)
			}
			code, _, stderr := blockRun(t, env, root, "", "install", "--skip-packages", "--yes")
			if code != 1 || !strings.Contains(stderr, tc.diagnostic) {
				t.Fatalf("%d %s", code, stderr)
			}
			info, e := os.Lstat(target)
			if e != nil || info.Mode() != targetInfo.Mode() {
				t.Fatalf("target changed: %v %v", info, e)
			}
			if tc.kind != "directory" {
				blockEqual(t, target, before)
			} else if _, e := os.Stat(target + "/keep"); e != nil {
				t.Fatal(e)
			}
			if tc.kind == "link" {
				link, e := os.Readlink(target)
				if e != nil || link != foreign {
					t.Fatalf("link %q %v", link, e)
				}
				blockEqual(t, foreign, []byte("personal\x00bytes\n"))
			}
			for _, p := range []string{paths.Config, paths.State} {
				if _, e := os.Lstat(p); !os.IsNotExist(e) {
					t.Fatalf("preflight created %s: %v", p, e)
				}
			}
		})
	}
}
func TestManagedBlockStateIdentityMismatch(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	target := home + "/.zprofile"
	statePath := paths.Resources + "/user-zprofile.state"
	original := blockRead(t, target)
	for _, tc := range []struct{ name, kind, target string }{{"kind", "file", target}, {"target", "block", target + ".other"}} {
		t.Run(tc.name, func(t *testing.T) {
			env := env
			state := managed.State{Kind: tc.kind, Status: "active", Target: tc.target, Reference: "-", Backup: "-", Checksum: "bogus-checksum"}
			if e := managed.WriteState(statePath, state); e != nil {
				t.Fatal(e)
			}
			before := blockRead(t, statePath)
			code, _, stderr := blockRun(t, env, root, "", "install", "--skip-packages", "--yes")
			if code != 1 || !strings.Contains(stderr, "State conflict for managed block") {
				t.Fatalf("%d %s", code, stderr)
			}
			blockEqual(t, target, original)
			blockEqual(t, statePath, before)
		})
	}
}
func TestOutdatedUserBlocksUpgradeInPlace(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, tc := range []struct{ name, platform, path, old string }{
		{"zprofile", "macos", ".zprofile", "# >>> Selfishell mise shims >>>\nif command -v mise >/dev/null 2>&1; then\n  eval \"$(command mise activate zsh --shims)\"\nfi\n# <<< Selfishell mise shims <<<\n"},
		{"ghostty", "macos", ".config/ghostty/config.ghostty", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, paths := blockHome(t, &env, tc.platform)
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			target := filepath.Join(home, tc.path)
			old := []byte(tc.old)
			if tc.name == "ghostty" {
				old = []byte("# >>> Selfishell ghostty >>>\nconfig-file = " + paths.Config + "/ghostty/config.ghostty\n# <<< Selfishell ghostty <<<\n")
			}
			current, e := managed.BlockContent("user-"+tc.name, paths.Config)
			if e != nil {
				t.Fatal(e)
			}
			surrounding := []byte("before=한글\r\n")
			suffix := []byte("after=\x00bytes")
			blockWrite(t, target, append(append(append([]byte{}, surrounding...), old...), suffix...))
			checksum, e := managed.ChecksumBytes(old)
			if e != nil {
				t.Fatal(e)
			}
			if e = managed.WriteState(paths.Resources+"/user-"+tc.name+".state", managed.State{Kind: "block", Status: "active", Target: target, Reference: "-", Backup: "-", Checksum: checksum}); e != nil {
				t.Fatal(e)
			}
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			want := append(append(append([]byte{}, surrounding...), current...), suffix...)
			blockEqual(t, target, want)
			active := blockState(t, paths, "user-"+tc.name)
			if active.Status != "active" || active.Checksum == checksum {
				t.Fatalf("state %+v", active)
			}
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			blockEqual(t, target, want)
		})
	}
}
func TestModifiedZprofileBlockDecisions(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, decision := range []string{"overwrite", "skip", "yes"} {
		t.Run(decision, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, paths := blockHome(t, &env, "macos")
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			target := home + "/.zprofile"
			clean := blockRead(t, target)
			clean = append([]byte("export BEFORE=1\r\n"), clean...)
			clean = append(clean, []byte("export AFTER=1")...)
			modified := bytes.Replace(clean, []byte("command mise activate zsh"), []byte("command mise activate --user-edited zsh"), 1)
			if bytes.Equal(modified, clean) {
				t.Fatal("fixture did not edit block")
			}
			blockWrite(t, target, modified)
			statePath := paths.Resources + "/user-zprofile.state"
			oldState := blockRead(t, statePath)
			later := filepath.Dir(paths.Config) + "/starship.toml"
			laterTarget := paths.Config + "/starship.toml"
			if decision == "skip" {
				if err := os.Remove(later); err != nil {
					t.Fatal(err)
				}
			}
			testutil.SetEnv(&env, "SELFISHELL_TEST_TTY", "1")
			args := []string{"install", "--skip-packages"}
			input := "y\ny\n"
			if decision == "skip" {
				input = "y\nn\n"
			}
			if decision == "yes" {
				args = append(args, "--yes")
				input = ""
			}
			code, out, stderr := blockRun(t, env, root, input, args...)
			if decision == "yes" {
				if code != 1 || !strings.Contains(stderr, "Managed block was modified; preserving it") {
					t.Fatalf("%d %s", code, stderr)
				}
			} else if code != 0 {
				t.Fatalf("%d %s %s", code, out, stderr)
			}
			if decision == "overwrite" {
				blockEqual(t, target, clean)
				backups, e := filepath.Glob(paths.State + "/backups/user-zprofile.backup.*")
				if e != nil || len(backups) != 1 {
					t.Fatalf("backups %v %v", backups, e)
				}
				blockEqual(t, backups[0], modified)
				if strings.Count(out, "Managed block was modified:") != 1 {
					t.Fatalf("prompt count: %s", out)
				}
			} else {
				blockEqual(t, target, modified)
				blockEqual(t, statePath, oldState)
				if _, e := os.Lstat(paths.State + "/backups"); !os.IsNotExist(e) {
					t.Fatalf("unexpected backup %v", e)
				}
				if decision == "skip" {
					if !strings.Contains(out, "Skipped modified managed block:") {
						t.Fatal(out)
					}
					link, err := os.Readlink(later)
					if err != nil || link != laterTarget {
						t.Fatalf("skip stopped later resource: link %q, error %v", link, err)
					}
					blockEqual(t, later, blockRead(t, root+"/config/shared/starship.toml"))
				}
			}
		})
	}
}

func TestUserBlocksAndGhosttyLifecycle(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, platform := range []string{"macos", "ubuntu"} {
		t.Run(platform, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, paths := blockHome(t, &env, platform)
			originals := map[string][]byte{
				".zshrc":    []byte("export BEFORE=한글\r\nalias tail=true"),
				".zprofile": []byte("export USER_ZPROFILE=kept"),
				".vimrc":    []byte("set background=dark\nset nocompatible\n"),
			}
			if platform == "ubuntu" {
				originals[".zshenv"] = []byte(`. "$HOME/.cargo/env"` + "\n")
			} else {
				originals[".zshenv"] = []byte("macOS personal zshenv\x00")
			}
			for name, data := range originals {
				blockWrite(t, home+"/"+name, data)
			}
			ghostty := filepath.Dir(paths.Config) + "/ghostty/config.ghostty"
			if platform == "macos" {
				blockWrite(t, ghostty, []byte("font-size = 14\r\ncursor-style = bar"))
			}
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			for name, original := range originals {
				target := home + "/" + name
				info, err := os.Lstat(target)
				if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0640 {
					t.Fatalf("%s user type/mode: %v %v", name, info, err)
				}
				got := blockRead(t, target)
				if !bytes.HasSuffix(got, original) {
					t.Fatalf("%s original suffix lost: %q", name, got)
				}
				marker := map[string]string{".zshrc": "# >>> Selfishell initialize >>>", ".zprofile": "# >>> Selfishell mise shims >>>", ".vimrc": "\" >>> Selfishell vimrc >>>", ".zshenv": "# >>> Selfishell zshenv >>>"}[name]
				if bytes.Count(got, []byte(marker)) != 1 {
					t.Fatalf("%s marker count: %q", name, got)
				}
				if name == ".zshenv" {
					out, e := runNativeZsh(home, "/usr/bin:/bin", "-dfic", `source "$HOME/.zshenv" 2>/dev/null; bindkey -lL main`)
					if e != nil || strings.TrimSpace(string(out)) != "bindkey -A emacs main" {
						t.Fatalf("inherited EDITOR keymap: %q %v", out, e)
					}
				}
				state := blockState(t, paths, map[string]string{".zshrc": "user-zshrc", ".zprofile": "user-zprofile", ".vimrc": "user-vimrc", ".zshenv": "user-zshenv"}[name])
				if state.Kind != "block" {
					t.Fatalf("%s state %+v", name, state)
				}
			}
			if platform == "macos" {
				got := blockRead(t, ghostty)
				defaults := []byte("config-file = " + paths.Config + "/ghostty/config.ghostty")
				override := []byte("config-file = ?user.ghostty")
				if bytes.Index(got, defaults) < 0 || bytes.Index(got, override) <= bytes.Index(got, defaults) || !bytes.HasSuffix(got, []byte("font-size = 14\r\ncursor-style = bar")) {
					t.Fatalf("ghostty order/bytes: %q", got)
				}
				blockEqual(t, paths.State+"/ghostty", []byte("1\n"))
				if _, e := os.Lstat(paths.Config + "/../ghostty/user.ghostty"); !os.IsNotExist(e) {
					t.Fatalf("created user override: %v", e)
				}
			}
			// Personal edits before and after the loader must survive dry-run, repeat, sync, and uninstall.
			zshrc := home + "/.zshrc"
			edited := append([]byte("alias PREFIX=true\n"), blockRead(t, zshrc)...)
			edited = append(edited, []byte("\nexport AFTER=1")...)
			blockWrite(t, zshrc, edited)
			blockOK(t, env, root, "update", "--tools-only", "--skip-packages", "--dry-run", "--yes")
			blockEqual(t, zshrc, edited)
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			blockOK(t, env, root, "update", "--tools-only", "--skip-packages", "--yes")
			blockEqual(t, zshrc, edited)
			blockOK(t, env, root, "uninstall", "--yes")
			wantZsh := append([]byte("alias PREFIX=true\n"), originals[".zshrc"]...)
			wantZsh = append(wantZsh, []byte("\nexport AFTER=1")...)
			blockEqual(t, zshrc, wantZsh)
			for name, data := range originals {
				if name != ".zshrc" {
					blockEqual(t, home+"/"+name, data)
				}
			}
			if platform == "macos" {
				info, err := os.Lstat(ghostty)
				if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0640 {
					t.Fatalf("Ghostty user type/mode: %v %v", info, err)
				}
				blockEqual(t, ghostty, []byte("font-size = 14\r\ncursor-style = bar"))
			}
		})
	}
}
func TestUserGhosttyOverrideIsUntouched(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, kind := range []string{"regular", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			env := env
			root, _, paths := blockHome(t, &env, "macos")
			override := filepath.Dir(paths.Config) + "/ghostty/user.ghostty"
			referent := filepath.Join(filepath.Dir(paths.Config), "personal-ghostty")
			original := []byte("theme = Catppuccin Mocha\nfont-size = 15\x00")
			if kind == "regular" {
				blockWrite(t, override, original)
			} else {
				blockWrite(t, referent, original)
				if e := os.MkdirAll(filepath.Dir(override), 0700); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(referent, override); e != nil {
					t.Fatal(e)
				}
			}
			check := func() {
				t.Helper()
				if kind == "regular" {
					info, e := os.Lstat(override)
					if e != nil || !info.Mode().IsRegular() {
						t.Fatalf("regular override %v %v", info, e)
					}
					blockEqual(t, override, original)
				} else {
					link, e := os.Readlink(override)
					if e != nil || link != referent {
						t.Fatalf("override link %q %v", link, e)
					}
					blockEqual(t, referent, original)
				}
			}
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			check()
			blockOK(t, env, root, "update", "--tools-only", "--skip-packages", "--yes")
			check()
			blockOK(t, env, root, "uninstall", "--yes")
			check()
		})
	}
}
func TestSavedDeclinedGhosttyChoiceStaysUntilGhosttyOption(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, _, paths := blockHome(t, &env, "macos")
	choice := paths.State + "/ghostty"
	entrypoint := filepath.Dir(paths.Config) + "/ghostty/config.ghostty"
	blockWrite(t, choice, []byte("0\n"))
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	blockEqual(t, choice, []byte("0\n"))
	for _, p := range []string{paths.Config + "/ghostty/config.ghostty", entrypoint, paths.Resources + "/user-ghostty.state"} {
		if _, e := os.Lstat(p); !os.IsNotExist(e) {
			t.Fatalf("declined Ghostty path %s: %v", p, e)
		}
	}
	if out := blockOK(t, env, root, "install", "--skip-packages", "--yes", "--ghostty", "--dry-run"); !strings.Contains(out, entrypoint) {
		t.Fatalf("dry-run plan lacks Ghostty: %s", out)
	}
	blockEqual(t, choice, []byte("0\n"))
	blockOK(t, env, root, "install", "--skip-packages", "--yes", "--ghostty")
	blockEqual(t, choice, []byte("1\n"))
	if !bytes.Contains(blockRead(t, entrypoint), []byte("# >>> Selfishell ghostty >>>")) {
		t.Fatal("Ghostty block missing")
	}
}

func TestZshenvNoninteractiveStatus(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, _ := blockHome(t, &env, "ubuntu")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")

	// Skip global startup files but let Zsh load the installed ~/.zshenv.
	out, err := runNativeZsh(home, "/usr/bin:/bin", "-dc", `print -r -- "$?"`)
	if err != nil || strings.TrimSpace(string(out)) != "0" {
		t.Errorf("initial Zsh status: got %q (%v), want 0", out, err)
	}
	script := filepath.Join(home, "hook.zsh")
	blockWrite(t, script, []byte("# No commands yet.\n"))
	if out, err := runNativeZsh(home, "/usr/bin:/bin", "-d", script); err != nil {
		t.Errorf("comment-only script: %v: %s", err, out)
	}
}

func TestZprofileActivatesPrivateMise(t *testing.T) {
	t.Parallel()
	var env process.Environment
	if _, e := os.Stat("/bin/zsh"); e != nil {
		t.Skip("native zsh unavailable")
	}
	for _, kind := range []string{"path", "private"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, _ := blockHome(t, &env, "macos")
			blockWrite(t, home+"/.zprofile", []byte("export USER_ZPROFILE=kept"))
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			marker := []byte("# >>> Selfishell mise shims >>>")
			if bytes.Count(blockRead(t, home+"/.zprofile"), marker) != 1 {
				t.Fatal("duplicate zprofile block")
			}
			bin := filepath.Join(home, "fakebin")
			if kind == "private" {
				bin = home + "/.local/bin"
			}
			if e := os.MkdirAll(bin, 0700); e != nil {
				t.Fatal(e)
			}
			script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >\"$HOME/mise-args\"\nprintf '%s\\n' 'export SELFISHELL_MISE_SHIMS_TEST=loaded'\n"
			blockWrite(t, bin+"/mise", []byte(script))
			if e := os.Chmod(bin+"/mise", 0700); e != nil {
				t.Fatal(e)
			}
			path := "/usr/bin:/bin"
			if kind == "path" {
				path = bin + ":" + path
			}
			out, e := runNativeZprofile(home, path)
			if e != nil || strings.TrimSpace(string(out)) != "loaded" {
				t.Fatalf("mise activation: %q %v", out, e)
			}
			blockEqual(t, home+"/mise-args", []byte("activate zsh --shims\n"))
			blockOK(t, env, root, "uninstall", "--yes")
			blockEqual(t, home+"/.zprofile", []byte("export USER_ZPROFILE=kept"))
		})
	}
}

func runNativeZprofile(home, path string) ([]byte, error) {
	return runNativeZsh(home, path, "-dfc", `source "$HOME/.zprofile"; print "${SELFISHELL_MISE_SHIMS_TEST-}"`)
}

// nativeZshTimeout covers a native zsh probe while the package's parallel
// tests load the runner; five seconds once timed out on macOS CI.
const nativeZshTimeout = 20 * time.Second

func runNativeZsh(home, path string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), nativeZshTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/zsh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 500 * time.Millisecond
	cmd.Env = []string{"HOME=" + home, "PATH=" + path, "TMPDIR=" + home, "MISE_DATA_DIR=" + home + "/mise/data", "EDITOR=nvim"}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	out, err := cmd.CombinedOutput()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	return out, err
}

func TestModifiedBlockBackupFailurePreservesTargetAndState(t *testing.T) {
	t.Parallel()
	var env process.Environment
	if os.Geteuid() == 0 {
		t.Skip("backup copy permission failure requires unprivileged process")
	}
	root, home, paths := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	target := home + "/.zprofile"
	modified := bytes.Replace(blockRead(t, target), []byte("command mise activate zsh"), []byte("command mise activate --user-edited zsh"), 1)
	if !bytes.Contains(modified, []byte("--user-edited")) {
		t.Fatal("bad conflict fixture")
	}
	blockWrite(t, target, modified)
	statePath := paths.Resources + "/user-zprofile.state"
	originalState := blockRead(t, statePath)
	backupDir := paths.State + "/backups"
	if err := os.Mkdir(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(backupDir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(backupDir, 0700) })
	testutil.SetEnv(&env, "SELFISHELL_TEST_TTY", "1")
	code, out, stderr := blockRun(t, env, root, "y\ny\n", "install", "--skip-packages")
	if code != 1 || strings.Contains(out, "Updated Selfishell block:") || stderr == "" {
		t.Fatalf("backup failure accepted: %d %q %q", code, out, stderr)
	}
	blockEqual(t, target, modified)
	blockEqual(t, statePath, originalState)
	entries, err := os.ReadDir(backupDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed backup left files: %v %v", entries, err)
	}
}
func TestModifiedBlockReplaceFailureIsRetryable(t *testing.T) {
	t.Parallel()
	var env process.Environment
	if os.Geteuid() == 0 {
		t.Skip("filesystem permission failure requires unprivileged process")
	}
	root, home, paths := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	target := home + "/.zprofile"
	clean := blockRead(t, target)
	modified := bytes.Replace(clean, []byte("command mise activate zsh"), []byte("command mise activate --user-edited zsh"), 1)
	if !bytes.Contains(modified, []byte("--user-edited")) {
		t.Fatal("bad conflict fixture")
	}
	blockWrite(t, target, modified)
	testutil.SetEnv(&env, "SELFISHELL_TEST_TTY", "1")
	if e := os.Chmod(home, 0500); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0700) })
	code, out, stderr := blockRun(t, env, root, "y\ny\n", "install", "--skip-packages")
	if e := os.Chmod(home, 0700); e != nil {
		t.Fatal(e)
	}
	if code != 1 || strings.Contains(out, "Updated Selfishell block:") || stderr == "" {
		t.Fatalf("replace failure accepted: %d %q %q", code, out, stderr)
	}
	blockEqual(t, target, modified)
	if state := blockState(t, paths, "user-zprofile"); state.Status != "pending" {
		t.Fatalf("state %+v", state)
	}
	temps, e := filepath.Glob(target + ".tmp.*")
	if e != nil || len(temps) != 0 {
		t.Fatalf("temporary files %v %v", temps, e)
	}
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	blockEqual(t, target, clean)
	if state := blockState(t, paths, "user-zprofile"); state.Status != "active" {
		t.Fatalf("state %+v", state)
	}
}

func TestInteractiveGhosttyChoiceDefaultsToInstall(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, tc := range []struct{ answer, want string }{{"", "1\n"}, {"y", "1\n"}, {"n", "0\n"}, {"no", "0\n"}} {
		t.Run("answer="+tc.answer, func(t *testing.T) {
			t.Parallel()
			env := env
			root, _, paths := blockHome(t, &env, "macos")
			testutil.SetEnv(&env, "SELFISHELL_TEST_TTY", "1")
			code, out, stderr := blockRun(t, env, root, "y\n"+tc.answer+"\n", "install", "--skip-packages")
			if code != 0 || !strings.Contains(out, "Install Ghostty terminal and managed configuration (recommended)? [Y/n] ") {
				t.Fatalf("%d %s %s", code, out, stderr)
			}
			blockEqual(t, paths.State+"/ghostty", []byte(tc.want))
		})
	}
}

func TestInstallGhosttyOptionRequiresMacOS(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, _, paths := blockHome(t, &env, "ubuntu")
	code, _, stderr := blockRun(t, env, root, "", "install", "--skip-packages", "--yes", "--ghostty")
	if code != 2 || !strings.Contains(stderr, "--ghostty is available only on macOS.") {
		t.Fatalf("%d %s", code, stderr)
	}
	if _, err := os.Lstat(paths.State + "/configured"); !os.IsNotExist(err) {
		t.Fatalf("configured after a rejected option: %v", err)
	}
}
