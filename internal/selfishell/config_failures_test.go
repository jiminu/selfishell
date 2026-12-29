package selfishell

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jiminu/selfishell/internal/lifecycle"
	"github.com/jiminu/selfishell/internal/managed"
	"github.com/jiminu/selfishell/internal/process"
	"github.com/jiminu/selfishell/internal/report"
	"github.com/jiminu/selfishell/internal/testutil"
)

func failureResource(t *testing.T, env process.Environment, root, name string) managed.Resource {
	t.Helper()
	all, err := lifecycle.ManagedResources(root, env)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("missing resource %s", name)
	return managed.Resource{}
}

func TestConfigurationFailureRetryPreservesOperationScope(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, tc := range []struct {
		name         string
		args         []string
		want         string
		platform     string
		savedGhostty bool
	}{
		{"install", []string{"install", "--yes"}, "selfishell install", "ubuntu", false},
		{"install-config-only", []string{"install", "--yes", "--skip-packages"}, "selfishell install --skip-packages", "ubuntu", false},
		{"update", []string{"update", "--tools-only", "--yes"}, "selfishell update --tools-only", "ubuntu", false},
		{"update-config-only", []string{"update", "--tools-only", "--skip-packages"}, "selfishell update --tools-only --skip-packages", "ubuntu", false},
		{"after-cli-update", []string{"update", "--continue-after-cli-update", "--skip-packages"}, "selfishell update --tools-only --skip-packages", "ubuntu", false},
		{"install-dry-run", []string{"install", "--skip-packages", "--dry-run"}, "", "ubuntu", false},
		{"update-dry-run", []string{"update", "--tools-only", "--skip-packages", "--dry-run"}, "", "ubuntu", false},
		{"saved-ghostty", []string{"install", "--yes"}, "selfishell install", "macos", true},
		{"ghostty", []string{"install", "--yes", "--ghostty"}, "selfishell install --ghostty", "macos", false},
		{"ghostty-config-only", []string{"install", "--yes", "--ghostty", "--skip-packages"}, "selfishell install --ghostty --skip-packages", "macos", false},
		{"ghostty-dry-run", []string{"install", "--ghostty", "--dry-run"}, "", "macos", false},
		{"windows-terminal", []string{"install", "--yes", "--windows-terminal"}, "selfishell install --windows-terminal", "ubuntu-wsl", false},
		{"windows-terminal-config-only", []string{"install", "--yes", "--windows-terminal", "--skip-packages"}, "selfishell install --windows-terminal --skip-packages", "ubuntu-wsl", false},
		{"windows-terminal-dry-run", []string{"install", "--windows-terminal", "--dry-run"}, "", "ubuntu-wsl", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := env
			var root, choice, settings string
			var paths managed.Paths
			failure := "vimrc.state"
			if tc.platform == "ubuntu-wsl" {
				var home, windowsHome string
				root, home, paths, windowsHome = windowsTerminalFixture(t, &env)
				settings = windowsHome + "/Microsoft/Windows Terminal/settings.json"
				choice = paths.State + "/windows-terminal.json"
				blockWrite(t, choice, []byte("{\"version\":1,\"enabled\":false}\n"))
				// Discovery succeeds, but preparation fails before the new choice is saved.
				if err := testutil.WriteFile(home+"/tools/wslpath", []byte("#!/bin/sh\ncase \"$*\" in\n *settings.json*) printf '%s\\n' \"$HOME/windows-localappdata/Microsoft/Windows Terminal/settings.json\";;\n *) exit 99;;\nesac\n"), 0700); err != nil {
					t.Fatal(err)
				}
				failure = "could not resolve Windows path"
			} else {
				root, paths = compactDiagnosticFixture(t, &env, tc.platform, tc.savedGhostty)
				blockWrite(t, paths.Resources+"/vimrc.state", []byte("invalid\n"))
				if tc.platform == "macos" {
					choice = paths.State + "/ghostty"
				}
			}
			original := map[string][]byte{}
			for _, path := range []string{choice, settings} {
				if path != "" {
					original[path] = blockRead(t, path)
				}
			}
			code, _, stderr := blockRun(t, env, root, "", tc.args...)
			if code != 1 || !strings.Contains(stderr, failure) {
				t.Fatalf("expected configuration failure: %d %q", code, stderr)
			}
			for path, data := range original {
				blockEqual(t, path, data)
			}
			if tc.want == "" {
				if strings.Contains(stderr, "retry with:") {
					t.Fatalf("dry run suggested a mutating retry: %q", stderr)
				}
			} else if strings.Count(stderr, "retry with:") != 1 || !strings.Contains(stderr, "retry with: "+tc.want+"\n") {
				t.Fatalf("missing scoped retry %q: %q", tc.want, stderr)
			}
		})
	}
}

func TestManagedMalformedStateStopsInstallWithoutMutation(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, _, paths := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	r := failureResource(t, env, root, "vimrc")
	state := paths.Resources + "/vimrc.state"
	original := blockRead(t, r.Target)
	blockWrite(t, state, []byte("2\nfile\nbogus\n"+r.Target+"\n-\n-\n123:4\n"))
	code, _, stderr := blockRun(t, env, root, "", "install", "--skip-packages", "--yes")
	if code != 1 || !strings.Contains(stderr, state) {
		t.Fatalf("%d %q", code, stderr)
	}
	blockEqual(t, r.Target, original)
	if _, err := os.Lstat(paths.State + "/backups"); !os.IsNotExist(err) {
		t.Fatalf("backup created: %v", err)
	}
}

func TestManagedMalformedLateStateStopsUninstallBeforeRemoval(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	loader := home + "/.zshrc"
	before := blockRead(t, loader)
	earlier := blockRead(t, paths.Config+"/zsh/zshrc")
	state := paths.Resources + "/user-zshrc.state"
	blockWrite(t, state, []byte("2\n"))
	code, _, stderr := blockRun(t, env, root, "", "uninstall", "--yes")
	if code != 1 || !strings.Contains(stderr, state) {
		t.Fatalf("%d %q", code, stderr)
	}
	blockEqual(t, loader, before)
	blockEqual(t, paths.Config+"/zsh/zshrc", earlier)
	blockEqual(t, paths.State+"/configured", []byte("1\n"))
}

func uninstallRelease(t *testing.T, paths managed.Paths) string {
	t.Helper()
	release := paths.Data + "/releases/1.0.0"
	blockWrite(t, release+"/bin/selfishell", []byte("fixture CLI"))
	if err := os.Symlink("releases/1.0.0", paths.Data+"/current"); err != nil {
		t.Fatal(err)
	}
	return release
}

func TestPurgePreflightsOverlappingDirectories(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, variable, base string }{
		{"cache-state", "XDG_CACHE_HOME", "/.local/state"},
		{"cache-config", "XDG_CACHE_HOME", "/.config"},
		{"state-config", "XDG_STATE_HOME", "/.config"},
		{"share-config", "XDG_CONFIG_HOME", "/custom/share"},
		{"share-state", "XDG_STATE_HOME", "/custom/share/selfishell/nested"},
		{"parent-alias", "XDG_CACHE_HOME", "/alias/.."},
		{"config-inside-state", "XDG_CONFIG_HOME", "/.local/state/selfishell/nested"},
		{"cache-inside-backups", "XDG_CACHE_HOME", "/.local/state/selfishell/backups"},
		{"cache-file", "XDG_CACHE_HOME", "/.local/state/selfishell/dependencies"},
		{"cache-link", "XDG_CACHE_HOME", "/.local/state/selfishell/retained-fonts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var env process.Environment
			home := t.TempDir()
			isolateHome(&env, home)
			testutil.SetEnv(&env, tc.variable, home+tc.base)
			paths, err := managed.UserPaths(env.Get)
			if err != nil {
				t.Fatal(err)
			}
			release := uninstallRelease(t, managed.Paths{Data: home + "/custom/share/selfishell"})
			blockWrite(t, paths.State+"/configured", []byte("1\n"))
			blockWrite(t, paths.Config+"/nvim/lua/plugins/dap_user.lua", []byte("return {}"))
			blockWrite(t, paths.State+"/backups/selfishell/personal", []byte("original"))
			blockWrite(t, paths.State+"/dependencies/selfishell", []byte("retained"))
			if err := os.Symlink(paths.Config, home+"/alias"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(paths.State+"/retained-fonts", 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("absent", paths.State+"/retained-fonts/selfishell"); err != nil {
				t.Fatal(err)
			}
			requirePurgeOverlap(t, env, release)
		})
	}
}

func requirePurgeOverlap(t *testing.T, env process.Environment, release string) {
	t.Helper()
	before := pathSnapshot(t, env.Get("HOME"))
	for _, flag := range []string{"--dry-run", "--yes"} {
		code, out, stderr := blockRun(t, env, release, "", "uninstall", "--restore", "--purge", flag)
		if code != 1 || !strings.Contains(stderr, "overlap") || out != "" {
			t.Errorf("%s: code=%d out=%q stderr=%q", flag, code, out, stderr)
		}
		if pathSnapshot(t, env.Get("HOME")) != before {
			t.Fatalf("%s changed the home before rejecting purge", flag)
		}
	}
}

func TestPurgeProtectsRestoredConfigInsideCache(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, _, paths := blockHome(t, &env, "ubuntu")
	configHome := paths.Cache + "/nested"
	testutil.SetEnv(&env, "XDG_CONFIG_HOME", configHome)
	personal := configHome + "/nvim/init.lua"
	blockWrite(t, personal, []byte("personal"))
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	release := uninstallRelease(t, paths)
	requirePurgeOverlap(t, env, release)
	blockOK(t, env, release, "uninstall", "--restore", "--yes")
	assertNoPath(t, configHome+"/selfishell")
	blockEqual(t, personal, []byte("personal"))
	requirePurgeOverlap(t, env, release)
	// Redirecting the managed directory elsewhere must not expose its siblings.
	if err := os.Symlink(t.TempDir(), configHome+"/selfishell"); err != nil {
		t.Fatal(err)
	}
	requirePurgeOverlap(t, env, release)
}

func TestPurgeProtectsReplacedConfigAtCachePath(t *testing.T) {
	t.Parallel()
	var env process.Environment
	_, home, paths := blockHome(t, &env, "ubuntu")
	testutil.SetEnv(&env, "XDG_CACHE_HOME", home+"/.config")
	blockWrite(t, paths.Config, []byte("personal"))
	requirePurgeOverlap(t, env, uninstallRelease(t, paths))
}

func TestPurgeAllowsSharedCacheAndReleases(t *testing.T) {
	t.Parallel()
	var env process.Environment
	_, home, paths := blockHome(t, &env, "ubuntu")
	testutil.SetEnv(&env, "XDG_CACHE_HOME", home+"/.local/share")
	release := uninstallRelease(t, paths)
	blockOK(t, env, release, "uninstall", "--purge", "--yes")
	assertNoPath(t, paths.Data)
}

func TestUninstallPreflightsSetupState(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "ubuntu")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	release := uninstallRelease(t, paths)
	loader := blockRead(t, home+"/.zshrc")
	marker := paths.State + "/configured"
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	blockWrite(t, marker+"/personal", []byte("keep"))
	choices := []string{paths.State + "/ghostty", paths.State + "/windows-terminal.json"}
	for _, path := range choices {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.Symlink(home+"/.zshrc", path); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"uninstall", "--restore", "--dry-run"},
		{"uninstall", "--restore", "--yes"},
		{"uninstall", "--restore", "--purge", "--yes"},
	} {
		code, _, stderr := blockRun(t, env, release, "", args...)
		if code != 1 || !strings.Contains(stderr, marker) {
			t.Fatalf("%v: %d %q", args, code, stderr)
		}
		for _, path := range choices {
			if !strings.Contains(stderr, path) {
				t.Fatalf("%v did not report %s: %q", args, path, stderr)
			}
			if target, err := os.Readlink(path); err != nil || target != home+"/.zshrc" {
				t.Fatalf("replaced link changed: %q %v", target, err)
			}
		}
		blockEqual(t, marker+"/personal", []byte("keep"))
		blockEqual(t, home+"/.zshrc", loader)
		blockEqual(t, release+"/bin/selfishell", []byte("fixture CLI"))
	}
}

func TestUninstallSetupStateRemovalFailureStopsPurgeAndCanRetry(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("directory permission failure requires an unprivileged process")
	}
	var env process.Environment
	root, _, paths := blockHome(t, &env, "ubuntu")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	release := uninstallRelease(t, paths)
	// Resource records can be removed, but the final setup files cannot.
	if err := os.Chmod(paths.State, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(paths.State, 0700) })
	for _, args := range [][]string{{"uninstall", "--yes"}, {"uninstall", "--purge", "--yes"}} {
		code, out, stderr := blockRun(t, env, release, "", args...)
		if code != 1 || !strings.Contains(stderr, paths.State+"/ghostty") || !strings.Contains(stderr, "retry") ||
			strings.Contains(out, "Selfishell configuration uninstalled.") {
			t.Fatalf("%v: %d %q %q", args, code, out, stderr)
		}
		blockEqual(t, paths.State+"/configured", []byte("1\n"))
		blockEqual(t, release+"/bin/selfishell", []byte("fixture CLI"))
	}
	if err := os.Chmod(paths.State, 0700); err != nil {
		t.Fatal(err)
	}
	blockOK(t, env, release, "uninstall", "--purge", "--yes")
	for _, path := range []string{paths.State + "/ghostty", paths.State + "/configured", release} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("retry left %s: %v", path, err)
		}
	}
}

func TestManagedEditedLoaderMarkerSurvivesBothOperations(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, _ := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	target := home + "/.zshrc"
	changed := bytes.Replace(blockRead(t, target), []byte("# <<< Selfishell initialize <<<"), []byte("# <<< Selfishell initialize changed <<<"), 1)
	blockWrite(t, target, changed)
	for _, args := range [][]string{{"install", "--skip-packages", "--yes"}, {"uninstall", "--yes"}} {
		if code, _, _ := blockRun(t, env, root, "", args...); code != 1 {
			t.Fatalf("%v: %d", args, code)
		}
		blockEqual(t, target, changed)
	}
}

func TestManagedInstallWithoutTerminalRequiresYes(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, _, paths := blockHome(t, &env, "macos")
	code, _, stderr := blockRun(t, env, root, "", "install", "--skip-packages")
	if code != 2 || !strings.Contains(stderr, "--yes") {
		t.Fatalf("%d %q", code, stderr)
	}
	if _, err := os.Lstat(paths.Config); !os.IsNotExist(err) {
		t.Fatalf("config created: %v", err)
	}
}

func TestManagedSameContentReplacedSymlinkIsPreserved(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	r := failureResource(t, env, root, "vimrc")
	statePath := paths.Resources + "/vimrc.state"
	stateBytes := blockRead(t, statePath)
	personal := home + "/personal-vimrc"
	if err := os.Rename(r.Target, personal); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(personal, r.Target); err != nil {
		t.Fatal(err)
	}
	personalBytes := blockRead(t, personal)
	for _, args := range [][]string{{"status"}, {"install", "--skip-packages", "--yes"}, {"uninstall", "--yes"}} {
		code, _, _ := blockRun(t, env, root, "", args...)
		if code == 0 {
			t.Fatalf("%v accepted replaced symlink", args)
		}
		if dest, err := os.Readlink(r.Target); err != nil || dest != personal {
			t.Fatalf("link: %q %v", dest, err)
		}
		blockEqual(t, personal, personalBytes)
		blockEqual(t, statePath, stateBytes)
	}
	state := blockState(t, paths, r.Name)
	m := lifecycle.Operation{Paths: paths, Reporter: report.ReportFunc(CLI{Env: env, Root: root}.report)}
	if err := m.InstallFile(r, true); err == nil {
		t.Fatal("preflight accepted replaced symlink")
	}
	if err := m.PreflightUninstall(lifecycle.ResourceState{Resource: r, State: state}, false); err == nil {
		t.Fatal("uninstall preflight accepted replaced symlink")
	}
}

func TestManagedUninstallDryRunPreviewsBackupWithoutMutation(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	target := filepath.Join(home, ".config/starship.toml")
	blockWrite(t, target, []byte("personal starship\n"))
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	state := blockState(t, paths, "user-starship")
	loader := blockRead(t, home+"/.zshrc")
	stateBytes := blockRead(t, paths.Resources+"/user-starship.state")
	output := blockOK(t, env, root, "uninstall", "--restore", "--dry-run")
	if !strings.Contains(output, "Would restore: "+state.Backup+" -> "+target) {
		t.Fatal(output)
	}
	if dest, err := os.Readlink(target); err != nil || dest != paths.Config+"/starship.toml" {
		t.Fatalf("link: %q %v", dest, err)
	}
	blockEqual(t, home+"/.zshrc", loader)
	blockEqual(t, paths.Resources+"/user-starship.state", stateBytes)
}

func TestManagedInterruptedBlockUninstallExplainsRetry(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, tc := range []struct {
		name, vimrc string
		diagnostics []string
	}{
		{"absent", "user vimrc\n", nil},
		{"malformed", "\" >>> Selfishell vimrc >>>\nuser vimrc\n", []string{"Cannot manage the Selfishell user-vimrc block", "Preserving the file."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, paths := blockHome(t, &env, "macos")
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			state := blockState(t, paths, "user-vimrc")
			state.Status = "pending"
			if err := managed.WriteState(paths.Resources+"/user-vimrc.state", state); err != nil {
				t.Fatal(err)
			}
			blockWrite(t, home+"/.vimrc", []byte(tc.vimrc))
			earlier := blockRead(t, paths.Config+"/zsh/zshrc")
			loader := blockRead(t, home+"/.zshrc")
			code, _, stderr := blockRun(t, env, root, "", "uninstall", "--yes")
			for _, want := range append(tc.diagnostics, "An interrupted install left this unfinished; run 'selfishell install', then uninstall again.") {
				if code != 1 || !strings.Contains(stderr, want) {
					t.Fatalf("%d %q, want %q", code, stderr, want)
				}
			}
			blockEqual(t, paths.Config+"/zsh/zshrc", earlier)
			blockEqual(t, home+"/.vimrc", []byte(tc.vimrc))
			blockEqual(t, home+"/.zshrc", loader)
			if blockState(t, paths, "user-vimrc").Status != "pending" {
				t.Fatal("pending state changed")
			}
			blockEqual(t, paths.State+"/configured", []byte("1\n"))
		})
	}
}

func TestManagedPendingLoaderAndFileRecoverExactBytes(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	loader := failureResource(t, env, root, "user-zshrc")
	file := failureResource(t, env, root, "zsh-common")
	user := []byte("original zshrc\n")
	blockWrite(t, loader.Target, user)
	content, err := managed.BlockContent(loader.Name, paths.Config)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := managed.ChecksumBytes(content)
	if err != nil {
		t.Fatal(err)
	}
	if err := managed.WriteState(paths.Resources+"/user-zshrc.state", managed.State{Kind: "block", Status: "pending", Target: loader.Target, Reference: "selfishell-zsh-loader-v1", Backup: "-", Checksum: sum}); err != nil {
		t.Fatal(err)
	}
	blockWrite(t, file.Target, []byte("preexisting managed path"))
	backup := file.Target + ".backup.interrupted"
	source := blockRead(t, file.Source)
	sum, err = managed.ChecksumBytes(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := managed.WriteState(paths.Resources+"/zsh-common.state", managed.State{Kind: "file", Status: "pending", Target: file.Target, Reference: "-", Backup: backup, Checksum: sum}); err != nil {
		t.Fatal(err)
	}
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	got := blockRead(t, home+"/.zshrc")
	if !bytes.Contains(got, user) || !bytes.Contains(got, content) {
		t.Fatalf("loader recovery %q", got)
	}
	if info, err := os.Lstat(loader.Target); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("loader type: %v %v", info, err)
	}
	if blockState(t, paths, loader.Name).Status != "active" {
		t.Fatal("loader still pending")
	}
	blockEqual(t, backup, []byte("preexisting managed path"))
	blockEqual(t, file.Target, source)
	if blockState(t, paths, file.Name).Status != "active" {
		t.Fatal("file still pending")
	}
}

func TestManagedMiseGlobalExistingTypesAndDirectoryPreflight(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, kind := range []string{"file", "dangling-link", "directory"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, paths := blockHome(t, &env, "macos")
			target := home + "/.config/mise/config.toml"
			other := home + "/other"
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "file":
				blockWrite(t, target, []byte("user file\n"))
			case "dangling-link":
				if err := os.Symlink(other, target); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(target, 0700); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Lstat(target)
			if err != nil {
				t.Fatal(err)
			}
			code, _, _ := blockRun(t, env, root, "", "install", "--skip-packages", "--yes")
			if kind == "directory" {
				if code != 1 {
					t.Fatalf("directory accepted: %d", code)
				}
				for _, path := range []string{paths.Config, paths.State, home + "/.config/mise/conf.d/selfishell.toml"} {
					if _, err := os.Lstat(path); !os.IsNotExist(err) {
						t.Fatalf("preflight wrote %s: %v", path, err)
					}
				}
			} else if code != 0 {
				t.Fatalf("%s install %d", kind, code)
			}
			after, err := os.Lstat(target)
			if err != nil || before.Mode().Type() != after.Mode().Type() {
				t.Fatalf("type changed: %v %v", after, err)
			}
			if kind == "dangling-link" {
				if a, _ := os.Readlink(target); a != other {
					t.Fatalf("link changed: %q", a)
				}
			}
			if kind == "file" {
				blockEqual(t, target, []byte("user file\n"))
			}
			if kind != "directory" {
				if _, err := os.Lstat(paths.Resources + "/mise-global.state"); !os.IsNotExist(err) {
					t.Fatalf("create-once acquired state: %v", err)
				}
			}
		})
	}
}

func TestManagedCacheOnlyInvalidatedByGeneratorChange(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	copyRoot := home + "/release"
	if err := os.Mkdir(copyRoot, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"packages.conf", "dependencies.conf"} {
		blockWrite(t, copyRoot+"/"+name, blockRead(t, root+"/"+name))
	}
	for _, path := range []string{"config/shared", "config/macos"} {
		if err := copyTree(root+"/"+path, copyRoot+"/"+path); err != nil {
			t.Fatal(err)
		}
	}
	blockOK(t, env, copyRoot, "install", "--skip-packages", "--yes")
	cache := []string{"zoxide-init.zsh", "fzf-init.zsh", "starship-init.zsh"}
	for _, name := range cache {
		blockWrite(t, paths.Cache+"/"+name, []byte("cached "+name))
	}
	check := func(present bool) {
		for _, name := range cache {
			path := paths.Cache + "/" + name
			if present {
				blockEqual(t, path, []byte("cached "+name))
			} else if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatalf("stale %s: %v", name, err)
			}
		}
	}
	blockOK(t, env, copyRoot, "install", "--skip-packages", "--yes")
	check(true)
	if err := testutil.AppendFile(copyRoot+"/config/shared/vimrc", []byte("\nset noshowmode\n")); err != nil {
		t.Fatal(err)
	}
	blockOK(t, env, copyRoot, "install", "--skip-packages", "--yes")
	check(true)
	if err := testutil.AppendFile(copyRoot+"/config/shared/zsh/interactive.zsh", []byte("\n# changed generator\n")); err != nil {
		t.Fatal(err)
	}
	blockOK(t, env, copyRoot, "install", "--skip-packages", "--yes", "--dry-run")
	check(true)
	blockOK(t, env, copyRoot, "install", "--skip-packages", "--yes")
	check(false)
}

func copyTree(source, target string) error {
	return filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		to := filepath.Join(target, rel)
		if info.IsDir() {
			return os.MkdirAll(to, info.Mode().Perm())
		}
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, to)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return testutil.WriteFile(to, data, info.Mode().Perm())
	})
}

func TestManagedUninstallGhosttyOrderAtRemovalFailure(t *testing.T) {
	t.Parallel()
	var env process.Environment
	if os.Geteuid() == 0 {
		t.Skip("directory permission failure requires an unprivileged process")
	}
	root, _, paths := blockHome(t, &env, "macos")
	blockWrite(t, paths.State+"/ghostty", []byte("1\n"))
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	parent := paths.Config + "/ghostty"
	if err := os.Chmod(parent, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0700) })
	code, out, _ := blockRun(t, env, root, "", "uninstall", "--yes")
	if code != 1 || strings.Contains(out, "Selfishell configuration uninstalled.") {
		t.Fatalf("uninstall: %d %q", code, out)
	}
	if _, err := os.Lstat(paths.Resources + "/user-ghostty.state"); !os.IsNotExist(err) {
		t.Fatalf("user block state remains: %v", err)
	}
	if bytes.Contains(blockRead(t, filepath.Dir(paths.Config)+"/ghostty/config.ghostty"), []byte("# >>> Selfishell ghostty >>>")) {
		t.Fatal("user block remains")
	}
	if _, err := os.Lstat(paths.Resources + "/ghostty-config.state"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths.Config + "/ghostty/config.ghostty"); err != nil {
		t.Fatal(err)
	}
	blockEqual(t, paths.State+"/configured", []byte("1\n"))
}

func TestManagedConflictSkipOverwriteAndOriginalRestore(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	r := failureResource(t, env, root, "vimrc")
	original := []byte("original before install\n")
	blockWrite(t, r.Target, original)
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	statePath := paths.Resources + "/vimrc.state"
	state := blockState(t, paths, r.Name)
	if state.Backup == "-" {
		t.Fatal("missing original backup")
	}
	blockEqual(t, state.Backup, original)
	modified := []byte("user edited managed vimrc\n")
	blockWrite(t, r.Target, modified)
	beforeState := blockRead(t, statePath)
	code, _, stderr := blockRun(t, env, root, "", "install", "--skip-packages", "--yes")
	if code != 1 || !strings.Contains(stderr, "Managed file was modified; preserving it") {
		t.Fatalf("yes: %d %q", code, stderr)
	}
	blockEqual(t, r.Target, modified)
	blockEqual(t, statePath, beforeState)
	if _, err := os.Lstat(paths.State + "/backups"); !os.IsNotExist(err) {
		t.Fatalf("conflict backup made on refusal: %v", err)
	}
	// Interactive skip preserves bytes and state, and a later resource proceeds.
	testutil.SetEnv(&env, "SELFISHELL_TEST_TTY", "1")
	if err := os.Remove(paths.Config + "/starship.toml"); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := blockRun(t, env, root, "y\nn\n", "install", "--skip-packages")
	if code != 0 || !strings.Contains(out, "Skipped modified managed file: "+r.Target) {
		t.Fatalf("skip: %d %q %q", code, out, stderr)
	}
	blockEqual(t, r.Target, modified)
	blockEqual(t, statePath, beforeState)
	blockEqual(t, paths.Config+"/starship.toml", blockRead(t, root+"/config/shared/starship.toml"))
	if _, err := os.Lstat(paths.State + "/backups"); !os.IsNotExist(err) {
		t.Fatalf("skip backup: %v", err)
	}
	code, out, stderr = blockRun(t, env, root, "y\ny\n", "install", "--skip-packages")
	if code != 0 || !strings.Contains(out, "Updated managed file: "+r.Target) || strings.Contains(out, "Installed managed file: "+r.Target) {
		t.Fatalf("overwrite: %d %q %q", code, out, stderr)
	}
	blockEqual(t, r.Target, blockRead(t, r.Source))
	sum, err := managed.Checksum(context.Background(), r.Source)
	if err != nil {
		t.Fatal(err)
	}
	if got := blockState(t, paths, r.Name); got.Backup != state.Backup || got.Checksum != sum {
		t.Fatalf("overwrite state: %+v, want backup %q and checksum %q", got, state.Backup, sum)
	}
	entries, err := os.ReadDir(paths.State + "/backups")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("conflict backups: %v", entries)
	}
	blockEqual(t, paths.State+"/backups/"+entries[0].Name(), modified)
	blockOK(t, env, root, "uninstall", "--restore", "--yes")
	blockEqual(t, r.Target, original)
	_ = home
}

func TestManagedReplacedLinkPreflightPreventsEarlierFileRepair(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	r := failureResource(t, env, root, "user-starship")
	statePath := paths.Resources + "/user-starship.state"
	beforeState := blockRead(t, statePath)
	if err := os.Remove(r.Target); err != nil {
		t.Fatal(err)
	}
	blockWrite(t, r.Target, []byte("user replaced link\n"))
	earlier := paths.Config + "/zsh/runtime.zsh"
	if err := os.Remove(earlier); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := blockRun(t, env, root, "", "install", "--skip-packages", "--yes")
	if code != 1 || !strings.Contains(stderr, "Managed link was replaced; preserving it") {
		t.Fatalf("%d %q", code, stderr)
	}
	blockEqual(t, r.Target, []byte("user replaced link\n"))
	blockEqual(t, statePath, beforeState)
	if _, err := os.Lstat(earlier); !os.IsNotExist(err) {
		t.Fatalf("earlier repaired: %v", err)
	}
	_ = home
}

func TestManagedLinkCreateFailureRollbackAndRetry(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	r := failureResource(t, env, root, "user-starship")
	original := []byte("preexisting user starship config\n")
	blockWrite(t, r.Target, original)
	var out bytes.Buffer
	m := lifecycle.Operation{Paths: paths, Reporter: report.ReportFunc(CLI{Env: env, Root: root, Out: &out}.report), Hooks: lifecycle.Hooks{CreateLink: func(string, string) error { return errors.New("injected link failure") }}}
	if err := m.InstallLink(r, false); err == nil {
		t.Fatal("link failure reported success")
	}
	blockEqual(t, r.Target, original)
	if _, err := os.Lstat(paths.Resources + "/user-starship.state"); !os.IsNotExist(err) {
		t.Fatalf("rolled back state remains: %v", err)
	}
	if strings.Contains(out.String(), "Linked:") {
		t.Fatal("false success")
	}
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	if dest, err := os.Readlink(r.Target); err != nil || dest != r.Source {
		t.Fatalf("retry link: %q %v", dest, err)
	}
	_ = home
}

func TestManagedMissingActiveLinkFailureStaysPendingAndRetries(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, _, paths := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	r := failureResource(t, env, root, "user-starship")
	if err := os.Remove(r.Target); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	m := lifecycle.Operation{Paths: paths, Reporter: report.ReportFunc(CLI{Env: env, Root: root, Out: &out}.report), Hooks: lifecycle.Hooks{CreateLink: func(string, string) error { return errors.New("injected link failure") }}}
	if err := m.InstallLink(r, false); err == nil {
		t.Fatal("link failure reported success")
	}
	if _, err := os.Lstat(r.Target); !os.IsNotExist(err) {
		t.Fatalf("partial target: %v", err)
	}
	if blockState(t, paths, r.Name).Status != "pending" {
		t.Fatal("failure claimed active")
	}
	if strings.Contains(out.String(), "Linked:") {
		t.Fatal("false success")
	}
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	if dest, err := os.Readlink(r.Target); err != nil || dest != r.Source {
		t.Fatalf("retry link: %q %v", dest, err)
	}
	if blockState(t, paths, r.Name).Status != "active" {
		t.Fatal("retry left pending")
	}
}

func TestManagedSourceCheckoutCanDisappearAfterInstall(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	copyRoot := home + "/release"
	if err := os.Mkdir(copyRoot, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"packages.conf", "dependencies.conf"} {
		blockWrite(t, copyRoot+"/"+name, blockRead(t, root+"/"+name))
	}
	for _, dir := range []string{"config/shared", "config/macos"} {
		if err := copyTree(root+"/"+dir, copyRoot+"/"+dir); err != nil {
			t.Fatal(err)
		}
	}
	blockOK(t, env, copyRoot, "install", "--skip-packages", "--yes")
	if err := os.RemoveAll(copyRoot); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"zsh/common.zsh", "zsh/update-notice.zsh", "vim/vimrc"} {
		if _, err := os.Stat(paths.Config + "/" + name); err != nil {
			t.Fatal(err)
		}
	}
	loader := home + "/.zshrc"
	if info, err := os.Lstat(loader); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("loader: %v %v", info, err)
	}
	if _, err := os.Stat("/bin/zsh"); err == nil {
		blockWrite(t, home+"/.zprofile", []byte("set -e\nsource \"$HOME/.zshrc\"\nSELFISHELL_MISE_SHIMS_TEST=loaded\n"))
		if output, err := runNativeZprofile(home, "/usr/bin:/bin"); err != nil || strings.TrimSpace(string(output)) != "loaded" {
			t.Fatalf("source after removal: %v %q", err, output)
		}
	}
}

func TestManagedDryRunConflictPreservesBytesAndPreviewsDecision(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, _, paths := blockHome(t, &env, "macos")
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	r := failureResource(t, env, root, "vimrc")
	statePath := paths.Resources + "/vimrc.state"
	modified := []byte("user_modified_data\n")
	blockWrite(t, r.Target, modified)
	state := blockRead(t, statePath)
	code, out, stderr := blockRun(t, env, root, "", "update", "--tools-only", "--skip-packages", "--dry-run")
	if code != 0 || stderr != "" || !strings.Contains(out, "Conflict: modified managed file: "+r.Target) || !strings.Contains(out, "Would require an overwrite or skip decision.") {
		t.Fatalf("%d %q %q", code, out, stderr)
	}
	blockEqual(t, r.Target, modified)
	blockEqual(t, statePath, state)
	if _, err := os.Lstat(paths.State + "/backups"); !os.IsNotExist(err) {
		t.Fatalf("backup created: %v", err)
	}
}

func TestManagedAtomicFileFailureKeepsOriginalAndPendingRetry(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, paths := blockHome(t, &env, "macos")
	r := failureResource(t, env, root, "vimrc")
	original := []byte("original existing file\n")
	blockWrite(t, r.Target, original)
	var out bytes.Buffer
	m := lifecycle.Operation{Paths: paths, Reporter: report.ReportFunc(CLI{Env: env, Root: root, Out: &out}.report), Hooks: lifecycle.Hooks{AtomicWrite: func(string, []byte, os.FileMode) error { return errors.New("injected copy/chmod/write failure") }}}
	if err := m.InstallFile(r, false); err == nil {
		t.Fatal("write failure reported success")
	}
	if strings.Contains(out.String(), "Installed managed file") {
		t.Fatal("false success")
	}
	if blockState(t, paths, r.Name).Status != "pending" {
		t.Fatal("failed write marked active")
	}
	state := blockState(t, paths, r.Name)
	blockEqual(t, state.Backup, original)
	if _, err := os.Lstat(r.Target); !os.IsNotExist(err) {
		t.Fatalf("partial target: %v", err)
	}
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	blockEqual(t, r.Target, blockRead(t, r.Source))
	if got := blockState(t, paths, r.Name).Backup; got != state.Backup {
		t.Fatalf("backup identity changed: %q", got)
	}
	_ = home
}

func TestManagedUpdateWriteFailureRetriesWithFreshProcess(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, backup := range []bool{false, true} {
		for _, outcome := range []string{"write-failed", "write-completed", "user-edited", "overwrite-failed"} {
			name := fmt.Sprintf("backup=%t/%s", backup, outcome)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				env := env
				changed := outcome == "user-edited"
				root, _, paths := blockHome(t, &env, "macos")
				r := failureResource(t, env, root, "vimrc")
				original := []byte("personal original\n")
				if backup {
					blockWrite(t, r.Target, original)
				}
				blockOK(t, env, root, "install", "--skip-packages", "--yes")
				before := blockRead(t, r.Target)
				saved := blockState(t, paths, r.Name).Backup
				// Use a separate source; testRelease may be shared by other tests.
				r.Source = filepath.Join(t.TempDir(), "new-vimrc")
				updated := append(bytes.Clone(before), []byte("\" new release\n")...)
				blockWrite(t, r.Source, updated)
				if outcome == "overwrite-failed" {
					before = []byte("personal edit before overwrite\n")
					blockWrite(t, r.Target, before)
				}
				var out bytes.Buffer
				m := lifecycle.Operation{Paths: paths, Reporter: report.ReportFunc(CLI{Env: env, Root: root, Out: &out}.report),
					Ask: func(string) (string, bool) { return "y", true }, // overwrite
					Hooks: lifecycle.Hooks{AtomicWrite: func(path string, data []byte, mode os.FileMode) error {
						if outcome == "write-completed" {
							if err := managed.WriteAtomic(path, data, mode); err != nil {
								return err
							}
						}
						return errors.New("injected interruption before active state commit")
					}}}
				if err := m.InstallFile(r, false); err == nil {
					t.Fatal("expected update failure")
				}
				want := before
				if outcome == "write-completed" {
					want = updated
				}
				blockEqual(t, r.Target, want)
				if outcome == "overwrite-failed" {
					entries, err := os.ReadDir(paths.State + "/backups")
					if err != nil || len(entries) != 1 {
						t.Fatalf("conflict backup: %v %v", entries, err)
					}
					blockEqual(t, paths.State+"/backups/"+entries[0].Name(), before)
				}
				if changed {
					blockWrite(t, r.Target, []byte("personal edit after failure\n"))
				}
				retry := lifecycle.Operation{Paths: paths, Reporter: report.ReportFunc(CLI{Env: env, Root: root, Out: &out}.report), Yes: true}
				for _, preflight := range []bool{true, false} {
					err := retry.InstallFile(r, preflight)
					if changed {
						if err == nil || !strings.Contains(err.Error(), "modified") {
							t.Fatalf("edit was not protected: %v", err)
						}
						blockEqual(t, r.Target, []byte("personal edit after failure\n"))
					} else if err != nil {
						t.Fatalf("retry preflight=%t: %v", preflight, err)
					}
				}
				if !changed {
					blockEqual(t, r.Target, updated)
					if state := blockState(t, paths, r.Name); state.Status != "active" || state.Backup != saved {
						t.Fatalf("retry state: %+v", state)
					}
				}
				if backup {
					blockEqual(t, saved, original)
				}
			})
		}
	}
}

func TestRestoreStateRemovalFailureCanRetryUninstall(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, kind := range []string{"file", "directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			env := env
			root, _, paths := blockHome(t, &env, "macos")
			r := failureResource(t, env, root, "user-nvim")
			if kind == "file" {
				r = failureResource(t, env, root, "vimrc")
				blockWrite(t, r.Target, []byte("personal original\n"))
			} else if kind == "directory" {
				blockWrite(t, r.Target+"/init.lua", []byte("personal original\n"))
			} else {
				if err := os.MkdirAll(filepath.Dir(r.Target), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("personal-nvim", r.Target); err != nil {
					t.Fatal(err)
				}
			}
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			state := blockState(t, paths, r.Name)
			var out bytes.Buffer
			m := lifecycle.Operation{Paths: paths, Reporter: report.ReportFunc(CLI{Env: env, Root: root, Out: &out}.report),
				Hooks: lifecycle.Hooks{RemoveState: func(string) error { return errors.New("injected state removal failure") }}}
			if err := m.RemoveResource(lifecycle.ResourceState{Resource: r, State: state}, true); err == nil {
				t.Fatal("expected state removal failure")
			}
			before, err := os.Lstat(r.Target)
			if err != nil {
				t.Fatal(err)
			}
			blockOK(t, env, root, "uninstall", "--restore", "--dry-run")
			blockOK(t, env, root, "uninstall", "--restore", "--yes")
			after, err := os.Lstat(r.Target)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("restored user path changed: %v", err)
			}
			if _, err := os.Lstat(paths.Resources + "/" + r.Name + ".state"); !os.IsNotExist(err) {
				t.Fatalf("state remains: %v", err)
			}
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			blockOK(t, env, root, "uninstall", "--restore", "--yes")
		})
	}
}

func TestInterruptedRestorePreflightAndRetry(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, situation := range []string{"before-move", "occupied", "both-missing", "after-move-user-edit"} {
		t.Run(situation, func(t *testing.T) {
			t.Parallel()
			env := env
			root, _, paths := blockHome(t, &env, "macos")
			r := failureResource(t, env, root, "user-starship")
			original := []byte("personal config\n")
			blockWrite(t, r.Target, original)
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			state := blockState(t, paths, r.Name)
			if err := os.Remove(r.Target); err != nil {
				t.Fatal(err)
			}
			state.Status = "restoring"
			statePath := paths.Resources + "/" + r.Name + ".state"
			if err := managed.WriteState(statePath, state); err != nil {
				t.Fatal(err)
			}
			switch situation {
			case "occupied":
				blockWrite(t, r.Target, []byte("late occupant\n"))
			case "both-missing":
				if err := os.Remove(state.Backup); err != nil {
					t.Fatal(err)
				}
			case "after-move-user-edit":
				if err := os.Rename(state.Backup, r.Target); err != nil {
					t.Fatal(err)
				}
				blockWrite(t, r.Target, []byte("personal edit after restore\n"))
			}
			before := blockRead(t, statePath)
			// Install must not adopt or back up a restore that has not finished.
			code, _, stderr := blockRun(t, env, root, "", "install", "--skip-packages", "--yes")
			if code != 1 || !strings.Contains(stderr, "selfishell uninstall --restore") {
				t.Fatalf("install did not explain recovery: %d %q", code, stderr)
			}
			blockEqual(t, statePath, before)
			if situation == "occupied" || situation == "both-missing" {
				// A later restore conflict must prevent removal of every resource.
				intact := paths.Config + "/zsh/common.zsh"
				managedBytes := blockRead(t, intact)
				code, _, stderr = blockRun(t, env, root, "", "uninstall", "--restore", "--yes")
				if code != 1 {
					t.Fatalf("unsafe restore accepted: %q", stderr)
				}
				blockEqual(t, intact, managedBytes)
				blockEqual(t, statePath, before)
				if situation == "occupied" {
					blockEqual(t, r.Target, []byte("late occupant\n"))
					blockEqual(t, state.Backup, original)
				}
				return
			}
			if situation == "before-move" {
				code, _, _ = blockRun(t, env, root, "", "uninstall", "--yes")
				if code != 1 {
					t.Fatal("pending restore silently abandoned")
				}
			}
			blockOK(t, env, root, "uninstall", "--restore", "--dry-run")
			blockEqual(t, statePath, before)
			if situation == "before-move" {
				blockEqual(t, state.Backup, original)
				if _, err := os.Lstat(r.Target); !os.IsNotExist(err) {
					t.Fatalf("dry-run restored target: %v", err)
				}
			}
			blockOK(t, env, root, "uninstall", "--restore", "--yes")
			want := original
			if situation == "after-move-user-edit" {
				want = []byte("personal edit after restore\n")
			}
			blockEqual(t, r.Target, want)
			if _, err := os.Lstat(statePath); !os.IsNotExist(err) {
				t.Fatalf("restore record remains: %v", err)
			}
		})
	}
}

func TestUninstallReportsRetainedOriginalBackup(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, _, paths := blockHome(t, &env, "macos")
	r := failureResource(t, env, root, "user-starship")
	original := []byte("personal starship config\n")
	blockWrite(t, r.Target, original)
	blockOK(t, env, root, "install", "--skip-packages", "--yes")
	backup := blockState(t, paths, r.Name).Backup
	out := blockOK(t, env, root, "uninstall", "--yes")
	if !strings.Contains(out, backup) {
		t.Fatalf("backup location not reported: %s", out)
	}
	blockEqual(t, backup, original)
}

func TestManagedBlockWriteFailureKeepsUserBytesPendingAndRetries(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, existing := range []bool{false, true} {
		name := "absent-target"
		if existing {
			name = "existing-target"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, paths := blockHome(t, &env, "macos")
			r := failureResource(t, env, root, "user-zshrc")
			original := []byte("original zshrc\n")
			if existing {
				blockWrite(t, r.Target, original)
			}
			var out bytes.Buffer
			m := lifecycle.Operation{Paths: paths, Reporter: report.ReportFunc(CLI{Env: env, Root: root, Out: &out}.report), Hooks: lifecycle.Hooks{AtomicWrite: func(string, []byte, os.FileMode) error { return errors.New("injected atomic write failure") }}}
			if err := m.InstallBlock(r, false); err == nil {
				t.Fatal("block write failure reported success")
			}
			if existing {
				blockEqual(t, r.Target, original)
			} else if _, err := os.Lstat(r.Target); !os.IsNotExist(err) {
				t.Fatalf("partial target: %v", err)
			}
			if blockState(t, paths, r.Name).Status != "pending" {
				t.Fatal("failed block marked active")
			}
			if strings.Contains(out.String(), "Added Selfishell block") {
				t.Fatal("false success")
			}
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			if !bytes.Contains(blockRead(t, home+"/.zshrc"), []byte("# >>> Selfishell initialize >>>")) {
				t.Fatal("retry did not add block")
			}
		})
	}
}

func TestManagedBlockRemovalFailureKeepsStateForRetry(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, point := range []string{"write", "state-removal"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			env := env
			root, _, paths := blockHome(t, &env, "macos")
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			r := failureResource(t, env, root, "user-zshrc")
			before := blockRead(t, r.Target)
			injected := errors.New("injected " + point + " failure")
			m := lifecycle.Operation{Paths: paths, Reporter: report.ReportFunc(CLI{Env: env, Root: root}.report)}
			if point == "write" {
				m.Hooks.AtomicWrite = func(string, []byte, os.FileMode) error { return injected }
			} else {
				m.Hooks.RemoveState = func(string) error { return injected }
			}
			if err := m.RemoveResource(lifecycle.ResourceState{Resource: r, State: blockState(t, paths, r.Name)}, false); err == nil {
				t.Fatal("removal reported success")
			}
			if point == "write" {
				blockEqual(t, r.Target, before)
			}
			if blockState(t, paths, r.Name).Status != "pending" {
				t.Fatal("failed removal cleared state")
			}
			// Repair through install first, then normal uninstall.
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			blockOK(t, env, root, "uninstall", "--yes")
			if bytes.Contains(blockRead(t, r.Target), []byte("# >>> Selfishell initialize >>>")) {
				t.Fatal("retry left block")
			}
		})
	}
}

func TestManagedFinalMarkerWriteFailureHasNoSuccess(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, marker := range []string{"configured", "ghostty"} {
		t.Run(marker, func(t *testing.T) {
			t.Parallel()
			env := env
			root, _, paths := blockHome(t, &env, "macos")
			blockOK(t, env, root, "install", "--skip-packages", "--yes")
			other := "ghostty"
			if marker == "ghostty" {
				other = "configured"
			}
			otherBytes := blockRead(t, paths.State+"/"+other)
			if err := os.Remove(paths.State + "/" + marker); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(paths.State+"/"+marker, 0700); err != nil {
				t.Fatal(err)
			}
			code, out, _ := blockRun(t, env, root, "", "install", "--skip-packages", "--yes")
			if code != 1 || strings.Contains(out, "Selfishell configuration installed.") {
				t.Fatalf("%s failure: %d %q", marker, code, out)
			}
			if info, err := os.Stat(paths.State + "/" + marker); err != nil || !info.IsDir() {
				t.Fatalf("marker changed: %v %v", info, err)
			}
			blockEqual(t, paths.State+"/"+other, otherBytes)
			if matches, err := filepath.Glob(paths.State + "/" + marker + ".tmp.*"); err != nil || len(matches) != 0 {
				t.Fatalf("temp remnants: %v %v", matches, err)
			}
			if err := os.Remove(paths.State + "/" + marker); err != nil {
				t.Fatal(err)
			}
			out = blockOK(t, env, root, "install", "--skip-packages", "--yes")
			if !strings.Contains(out, "Selfishell configuration installed.") {
				t.Fatalf("retry missing success: %q", out)
			}
			for name, want := range map[string][]byte{"configured": []byte("1\n"), "ghostty": []byte("1\n")} {
				path := paths.State + "/" + name
				info, err := os.Lstat(path)
				if err != nil || !info.Mode().IsRegular() {
					t.Fatalf("retry marker %s: %v %v", name, info, err)
				}
				blockEqual(t, path, want)
			}
		})
	}
}
