package selfishell

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jiminu/selfishell/internal/managed"
	"github.com/jiminu/selfishell/internal/process"
	"github.com/jiminu/selfishell/internal/testutil"
)

func neovimFixture(t *testing.T, env *process.Environment) (*PackageOperation, managed.Paths, string, string, string, string) {
	t.Helper()
	op, paths, manifest, home := dependencyFixture(t, env)
	root := home + "/release"
	testutil.WriteTestFile(t, root+"/config/shared/mise.toml", "[tools]\n", 0600)
	repo := home + "/lazy-source"
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	testutil.GitCommand(t, repo, "init", "--quiet")
	testutil.WriteTestFile(t, repo+"/init.lua", "return true\n", 0600)
	testutil.GitCommand(t, repo, "add", ".")
	testutil.GitCommand(t, repo, "commit", "--quiet", "-m", "initial")
	head := testutil.GitCommand(t, repo, "rev-parse", "HEAD")
	testutil.WriteTestFile(t, manifest, fmt.Sprintf("nvim-plugin folke/lazy.nvim %s all all %s - - -\nnvim-plugin demo/one %s all all %s - - -\n", head, repo, head, repo), 0600)
	bin := home + "/bin"
	testutil.WriteTestFile(t, bin+"/nvim", `#!/bin/sh
printf '%s\n' "$*" >> "$NVIM_LOG"
case "$*" in *'Lazy! sync'*) mkdir -p "$XDG_DATA_HOME/nvim/lazy"; git clone -q "$LAZY_SOURCE" "$XDG_DATA_HOME/nvim/lazy/lazy-source" ;; esac
case "$*" in *nvim-treesitter*) exit "${PARSER_EXIT:-0}" ;; esac
`, 0755)
	testutil.SetEnv(env, "NVIM_LOG", home+"/nvim.log")
	testutil.SetEnv(env, "LAZY_SOURCE", repo)
	op.Process.Env = append(env.List(), "HOME="+home, "XDG_DATA_HOME="+home+"/data", "PATH="+bin+":/usr/bin:/bin", "NVIM_LOG="+home+"/nvim.log", "LAZY_SOURCE="+repo)
	return op, paths, root, manifest, home, head
}

func TestNeovimBootstrapsSyncsAndSkipsMatchingPins(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, paths, root, manifest, home, head := neovimFixture(t, &env)
	if err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false); err != nil {
		t.Fatal(err)
	}
	for _, checkout := range []string{home + "/data/selfishell/nvim/lazy/lazy.nvim", home + "/data/nvim/lazy/lazy-source"} {
		if got := testutil.GitCommand(t, checkout, "rev-parse", "HEAD"); got != head {
			t.Fatalf("%s: %s", checkout, got)
		}
	}
	data, _ := os.ReadFile(home + "/nvim.log")
	if strings.Count(string(data), "Lazy! sync") != 1 || strings.Count(string(data), "nvim-treesitter") != 1 {
		t.Fatalf("nvim calls: %s", data)
	}
	if strings.Count(string(data), "\n") != 2 {
		t.Fatalf("unexpected Neovim call count: %s", data)
	}
	if origin := testutil.GitCommand(t, home+"/data/selfishell/nvim/lazy/lazy.nvim", "remote", "get-url", "origin"); origin != home+"/lazy-source" {
		t.Fatalf("lazy cloned unapproved source: %s", origin)
	}
	if err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(home + "/nvim.log")
	if strings.Count(string(data), "Lazy! sync") != 1 || strings.Count(string(data), "nvim-treesitter") != 2 {
		t.Fatalf("unnecessary sync: %s", data)
	}
	// lazy.nvim does not clean its legacy readme cache, files, or symlinks.
	testutil.WriteTestFile(t, home+"/data/nvim/lazy/readme/personal.txt", "keep", 0600)
	testutil.WriteTestFile(t, home+"/data/nvim/lazy/personal.txt", "keep", 0600)
	if err := os.Symlink(home+"/lazy-source", home+"/data/nvim/lazy/local-plugin"); err != nil {
		t.Fatal(err)
	}
	if err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(home + "/nvim.log")
	if strings.Count(string(data), "Lazy! sync") != 1 {
		t.Fatalf("ignored cleanup entries triggered sync: %s", data)
	}
	testutil.GitCommand(t, home, "clone", "-q", home+"/lazy-source", home+"/data/nvim/lazy/removed-plugin")
	testutil.WriteTestFile(t, home+"/data/nvim/lazy/removed-plugin/doc/tags", "generated\n", 0600)
	if err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(home + "/nvim.log")
	if strings.Count(string(data), "Lazy! sync") != 2 {
		t.Fatalf("extra plugin did not trigger sync: %s", data)
	}
}

func TestNeovimPreservesUserDataInUndeclaredPluginPaths(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, shape := range []string{"modified", "untracked", "ignored", "non-git", "broken-git", "bootstrap-name"} {
		t.Run(shape, func(t *testing.T) {
			t.Parallel()
			env := env
			op, paths, root, manifest, home, _ := neovimFixture(t, &env)
			target := home + "/data/nvim/lazy/removed-plugin"
			if shape == "bootstrap-name" {
				target = home + "/data/nvim/lazy/lazy.nvim"
			}
			userFile := target + "/personal.txt"
			want := "preserving it"
			switch shape {
			case "modified", "untracked", "ignored":
				testutil.GitCommand(t, home, "clone", "-q", home+"/lazy-source", target)
				if shape == "modified" {
					userFile = target + "/init.lua"
				} else if shape == "ignored" {
					testutil.WriteTestFile(t, target+"/.gitignore", "personal.txt\n", 0600)
					testutil.GitCommand(t, target, "add", ".gitignore")
					testutil.GitCommand(t, target, "commit", "-qm", "ignore personal file")
				}
			case "broken-git":
				if err := os.MkdirAll(target+"/.git", 0700); err != nil {
					t.Fatal(err)
				}
				want = "Could not inspect Neovim plugin checkout"
			}
			testutil.WriteTestFile(t, userFile, "keep personal data\n", 0600)
			for range 2 {
				err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false)
				if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), target) {
					t.Fatalf("unsafe plugin path: %v", err)
				}
				if got := testutil.ReadTestFile(t, userFile); got != "keep personal data\n" {
					t.Fatalf("personal data changed: %q", got)
				}
				if _, err := os.Stat(home + "/nvim.log"); !os.IsNotExist(err) {
					t.Fatalf("invoked Neovim before cleanup preflight: %v", err)
				}
			}
		})
	}
}

func TestNeovimReportsConcurrentCheckFailuresInDeclarationOrder(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, paths, root, manifest, home, head := neovimFixture(t, &env)
	lines := fmt.Sprintf("nvim-plugin folke/lazy.nvim %s all all %s/lazy-source - - -\n", head, home)
	var plugins []string
	for i := range 2*process.ProbeLimit + 2 {
		name := fmt.Sprintf("plugin%02d", i)
		lines += fmt.Sprintf("nvim-plugin demo/%s %s all all %s/sources/%s - - -\n", name, head, home, name)
		plugins = append(plugins, home+"/data/nvim/lazy/"+name)
		testutil.GitCommand(t, home, "clone", "-q", home+"/lazy-source", plugins[i])
	}
	testutil.WriteTestFile(t, manifest, lines, 0600)
	if err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(home + "/nvim.log"); err != nil {
		t.Fatal(err)
	}
	// Earlier failures win regardless of which concurrent check finishes first.
	testutil.WriteTestFile(t, plugins[3]+"/init.lua", "dirty 3\n", 0600)
	if err := os.RemoveAll(plugins[6] + "/.git"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(plugins[6]+"/.git", 0700); err != nil {
		t.Fatal(err)
	}
	testutil.WriteTestFile(t, plugins[9]+"/init.lua", "dirty 9\n", 0600)
	if err := os.RemoveAll(plugins[12]); err != nil {
		t.Fatal(err)
	}
	testutil.WriteTestFile(t, plugins[12], "user data", 0600)
	lazy := home + "/data/selfishell/nvim/lazy/lazy.nvim"
	testutil.WriteTestFile(t, lazy+"/user-file", "keep", 0600)
	stdin := strings.NewReader("terminal input")
	op.Process.In = stdin
	for _, step := range []struct {
		want string
		fix  func()
	}{
		{"lazy.nvim checkout was modified; preserving it: " + lazy, func() {
			if os.Remove(lazy+"/user-file") != nil {
				t.Fatal("lazy.nvim user file lost")
			}
		}},
		{"Neovim plugin checkout was modified; preserving it: " + plugins[3] + ".", func() { testutil.GitCommand(t, plugins[3], "checkout", "--", ".") }},
		{"Could not inspect Neovim plugin checkout: " + plugins[6] + ":", func() { os.RemoveAll(plugins[6]) }},
		{"Neovim plugin checkout was modified; preserving it: " + plugins[9] + ".", func() { testutil.GitCommand(t, plugins[9], "checkout", "--", ".") }},
		{"Neovim plugin path is not an approved Git checkout; preserving it: " + plugins[12], nil},
	} {
		for range 3 {
			err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false)
			if err == nil || !strings.Contains(err.Error(), step.want) {
				t.Fatalf("want %q, got %v", step.want, err)
			}
		}
		if step.fix != nil {
			step.fix()
		}
	}
	if _, err := os.Stat(home + "/nvim.log"); !os.IsNotExist(err) {
		t.Fatalf("ran nvim despite a failed check: %v", err)
	}
	if got := testutil.ReadTestFile(t, plugins[12]); got != "user data" {
		t.Fatalf("preserved path changed: %q", got)
	}
	if stdin.Len() != len("terminal input") {
		t.Fatal("a concurrent check read the caller's stdin")
	}
}

func TestNeovimDryRunAndMissingBinaryDoNotMutate(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, paths, root, manifest, home, _ := neovimFixture(t, &env)
	if err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(home + "/data/selfishell/nvim/lazy/lazy.nvim"); !os.IsNotExist(err) {
		t.Fatalf("dry-run mutated: %v", err)
	}
	if _, err := os.Stat(home + "/nvim.log"); !os.IsNotExist(err) {
		t.Fatalf("dry-run invoked Neovim: %v", err)
	}
	plan := op.Process.Out.(*bytes.Buffer).String()
	for _, line := range []string{"Would sync declared Neovim plugins.", "Would sync lazy.nvim bootstrap repository.", "Would update installed Tree-sitter parsers."} {
		if !strings.Contains(plan, line) {
			t.Fatalf("dry-run omitted %q: %s", line, plan)
		}
	}
	if err := os.Remove(home + "/bin/nvim"); err != nil {
		t.Fatal(err)
	}
	// Keep an installed host Neovim from satisfying the missing-binary case.
	op.Process = process.WithEnvironment(op.Process, map[string]string{"PATH": home + "/bin"})
	if err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false); err == nil || !strings.Contains(err.Error(), "Could not locate Neovim") {
		t.Fatalf("missing nvim: %v", err)
	}
	if _, err := os.Stat(home + "/data/selfishell/nvim/lazy/lazy.nvim"); !os.IsNotExist(err) {
		t.Fatalf("missing nvim cloned: %v", err)
	}
}

func TestNeovimParserFailureWarns(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, paths, root, manifest, _, _ := neovimFixture(t, &env)
	op.Process.Env = append(op.Process.Env, "PARSER_EXIT=1")
	if err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(op.Process.Err.(*bytes.Buffer).String(), "Could not update Tree-sitter parsers") {
		t.Fatal("missing warning")
	}
}

func TestManagedNeovimIgnoresCallerProfile(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, _, _, home := dependencyFixture(t, &env)
	root := home + "/release"
	testutil.WriteTestFile(t, root+"/config/shared/mise.toml", "[tools]\n", 0600)
	op.Process.Env = env.With(map[string]string{
		"NVIM_APPNAME": "other", "VIMINIT": "source personal.vim",
	}, "WSL_DISTRO_NAME")
	nvim, mise := home+"/bin/nvim", home+"/bin/mise"
	testutil.WriteTestFile(t, nvim, `#!/bin/sh
printf '%s|%s|%s' "${NVIM_APPNAME+set}" "${VIMINIT+set}" "$XDG_DATA_HOME"
`, 0755)
	testutil.WriteTestFile(t, mise, "#!/bin/sh\nshift 4\nexec \"$@\"\n", 0755)
	for _, runner := range []string{"", mise} {
		got, err := op.neovim().Run(context.Background(), root, nvim, runner, "--headless", "+qa")
		if err != nil || got != "||"+home+"/data" {
			t.Errorf("runner=%q: child environment %q, error %v", runner, got, err)
		}
	}
}

func TestNeovimUsesManagedMiseResolutionAndExec(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, paths, root, manifest, home, _ := neovimFixture(t, &env)
	if err := os.MkdirAll(home+"/.local/bin", 0700); err != nil {
		t.Fatal(err)
	}
	testutil.WriteTestFile(t, home+"/.local/bin/mise", `#!/bin/sh
printf '%s|%s|%s|%s\n' "$PWD" "$MISE_GLOBAL_CONFIG_FILE" "$(printf '%s' "$*" | tr '\n' ' ')" "$HOME" >> "$MISE_LOG"
if [ "$3" = which ]; then printf '%s\n' "$MANAGED_NVIM"; exit 0; fi
if [ "$3" = exec ]; then shift 4; "$@"; exit; fi
`, 0755)
	managedNvim := home + "/managed/nvim"
	testutil.WriteTestFile(t, managedNvim, `#!/bin/sh
printf '%s\n' "$*" >> "$NVIM_LOG"
case "$*" in *'Lazy! sync'*) mkdir -p "$XDG_DATA_HOME/nvim/lazy"; git clone -q "$LAZY_SOURCE" "$XDG_DATA_HOME/nvim/lazy/lazy-source" ;; esac
`, 0755)
	op.Process.Env = append(env.List(), "HOME="+home, "XDG_DATA_HOME="+home+"/data", "PATH=/usr/bin:/bin", "MISE_LOG="+home+"/mise.log", "MANAGED_NVIM="+managedNvim, "NVIM_LOG="+home+"/nvim.log", "LAZY_SOURCE="+home+"/lazy-source")
	if err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false); err != nil {
		t.Fatal(err)
	}
	if err := op.UpdateDefaultLSP(context.Background(), root, paths, false); err != nil {
		t.Fatal(err)
	}
	log, _ := os.ReadFile(home + "/mise.log")
	if strings.Count(string(log), "which nvim") != 1 || strings.Count(string(log), "exec -- "+managedNvim) != 3 || !strings.Contains(string(log), root+"/config/shared/mise.toml") {
		t.Fatalf("mise resolution/exec: %s", log)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		if !strings.HasSuffix(strings.Split(line, "|")[0], "/release/config/shared") {
			t.Fatalf("inherited caller project cwd: %s", line)
		}
	}
}

func TestNeovimMiseResolutionReusesOnlyAnExecutableSuccess(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, paths, root, _, home, _ := neovimFixture(t, &env)
	testutil.WriteTestFile(t, home+"/.local/bin/mise", `#!/bin/sh
printf '%s\n' "$*" >> "$MISE_LOG"
[ "$3" = which ] && [ -f "$HOME/which-ok" ] && printf '%s\n' "$MANAGED_NVIM"
[ -f "$HOME/which-ok" ]
`, 0755)
	managed := home + "/managed/nvim"
	testutil.WriteTestFile(t, managed, "#!/bin/sh\n", 0755)
	op.Process.Env = append(op.Process.Env, "MISE_LOG="+home+"/mise.log", "MANAGED_NVIM="+managed)
	resolve := func(want string, calls int) {
		t.Helper()
		nvim, _, err := op.neovim().Locate(context.Background(), root, paths)
		if err != nil || nvim != want {
			t.Fatalf("resolved %q %v, want %q", nvim, err, want)
		}
		if got := strings.Count(testutil.ReadTestFile(t, home+"/mise.log"), "which nvim"); got != calls {
			t.Fatalf("which calls %d, want %d", got, calls)
		}
	}
	resolve(home+"/bin/nvim", 1)
	resolve(home+"/bin/nvim", 2) // a failed resolution is retried
	testutil.WriteTestFile(t, home+"/which-ok", "", 0600)
	resolve(managed, 3)
	resolve(managed, 3)
	if err := os.Remove(managed); err != nil {
		t.Fatal(err)
	}
	resolve(home+"/bin/nvim", 4)
}

func TestNeovimVerificationFailureSurfacesSyncLog(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, paths, root, manifest, home, _ := neovimFixture(t, &env)
	testutil.WriteTestFile(t, home+"/bin/nvim", "#!/bin/sh\nprintf 'sync diagnostic\\n'\n", 0755)
	err := op.InstallNeovimPlugins(context.Background(), root, paths, manifest, false)
	if err == nil || !strings.Contains(err.Error(), "missing after sync") {
		t.Fatalf("verification: %v", err)
	}
	if !strings.Contains(op.Process.Err.(*bytes.Buffer).String(), "sync diagnostic") {
		t.Fatal("sync log hidden on verification failure")
	}
}
