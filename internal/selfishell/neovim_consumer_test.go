package selfishell

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jiminu/selfishell/internal/managed"
	"github.com/jiminu/selfishell/internal/neovim"
	"github.com/jiminu/selfishell/internal/process"
	"github.com/jiminu/selfishell/internal/testutil"
)

func TestPinnedNeovimConsumer(t *testing.T) {
	t.Parallel()
	var env process.Environment
	if os.Getenv("SELFISHELL_PINNED_NEOVIM_E2E") != "1" {
		t.Skip("requires SELFISHELL_PINNED_NEOVIM_E2E=1")
	}
	root, home := testRelease(t), t.TempDir()
	isolateHome(&env, home)
	testutil.SetEnv(&env, "XDG_CONFIG_HOME", home+"/.config")
	testutil.SetEnv(&env, "XDG_DATA_HOME", home+"/.local/share")
	testutil.SetEnv(&env, "XDG_STATE_HOME", home+"/.local/state")
	testutil.SetEnv(&env, "XDG_CACHE_HOME", home+"/.cache")
	testutil.SetEnv(&env, "MISE_DATA_DIR", home+"/.local/share/mise")
	testutil.SetEnv(&env, "MISE_STATE_DIR", home+"/.local/state/mise")
	testutil.SetEnv(&env, "MISE_CACHE_DIR", home+"/.cache/mise")
	testutil.SetEnv(&env, "SHELL", "/bin/zsh")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	var output bytes.Buffer
	p := process.Process{Out: &output, Err: &output, Env: DeveloperToolEnv(root, env)}
	if err := ProvisionDeveloper(ctx, root, "neovim-e2e", p); err != nil {
		t.Fatalf("pin provision: %v\n%s", err, output.String())
	}
	if code, _, stderr := commandResult(env, root, "install", "--skip-packages", "--yes"); code != 0 {
		t.Fatalf("config install: %s", stderr)
	}
	paths, err := managed.UserPaths(env.Get)
	if err != nil {
		t.Fatal(err)
	}
	mise := home + "/.local/bin/mise"
	op := &PackageOperation{Process: p}
	output.Reset()
	if err := op.InstallNeovimPlugins(ctx, root, paths, root+"/dependencies.conf", false); err != nil {
		t.Fatalf("Neovim plugin provisioning: %v\n%s", err, output.String())
	}
	deps, err := ReadDependencies(root + "/dependencies.conf")
	if err != nil {
		t.Fatal(err)
	}
	for _, dep := range deps {
		if dep.Kind != "nvim-plugin" {
			continue
		}
		path, err := neovim.PluginPath(paths, dep)
		if err != nil {
			t.Fatal(err)
		}
		actual, err := neovim.GitHead(ctx, op.Process, path)
		if err != nil || actual != dep.Version {
			t.Fatalf("plugin %s HEAD %s want %s: %v", dep.Name, actual, dep.Version, err)
		}
	}
	if _, err := os.Stat(paths.State + "/nvim/lazy-lock.json"); err != nil {
		t.Fatal("runtime lock missing", err)
	}
	if _, err := os.Lstat(paths.Config + "/nvim/lazy-lock.json"); !os.IsNotExist(err) {
		t.Fatal("runtime lock polluted managed config")
	}
	if err := op.UpdateDefaultLSP(ctx, root, paths, false); err != nil {
		t.Fatalf("default LSP provisioning: %v\n%s", err, output.String())
	}
	receipts, err := filepath.Glob(home + "/.local/share/nvim/mason/packages/*/mason-receipt.json")
	if err != nil || len(receipts) != 8 {
		t.Fatalf("default LSP receipts: %v %v\n%s", receipts, err, output.String())
	}
	installed := make(map[string]time.Time)
	for _, receipt := range receipts {
		info, err := os.Stat(receipt)
		if err != nil {
			t.Fatal(err)
		}
		installed[receipt] = info.ModTime()
	}
	if err := op.UpdateDefaultLSP(ctx, root, paths, false); err != nil {
		t.Fatalf("repeated default LSP update: %v\n%s", err, output.String())
	}
	for receipt, modified := range installed {
		if info, err := os.Stat(receipt); err != nil || !info.ModTime().Equal(modified) {
			t.Fatalf("current LSP was reinstalled: %s %v", receipt, err)
		}
	}
	nvim, _, err := op.neovim().Locate(ctx, root, paths)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := op.neovim().Run(ctx, root, nvim, mise, "--headless", "+lua "+`
local ok, message = pcall(function()
  require("lazy").load({ plugins = { "mason.nvim", "mason-lspconfig.nvim", "blink.cmp" } })
  local blink = require("blink.cmp.config")
  local icon = blink.appearance.kind_icons.Function
  assert(icon and icon ~= "", "Missing completion kind icon from the snacks picker config")
  local mapping = require("mason-lspconfig.mappings").get_mason_map().lspconfig_to_package
  for _, specifier in ipairs(require("config.languages").lsp) do
    local server, version = require("mason-core.package").Parse(specifier)
    local package = require("mason-registry").get_package(mapping[server])
    assert(version and package:get_installed_version() == version, "Wrong installed version for " .. specifier)
  end
end)
if not ok then vim.api.nvim_err_writeln(tostring(message)); vim.cmd("cquit") end
`, "+qa"); err != nil {
		t.Fatalf("approved LSP versions: %v\n%s", err, output.String())
	}
	runDefaultLSPSelection(t, root, nvim)
	runNeovimGitRemote(t, root, nvim, home+"/.local/share/nvim/lazy")
	// Neovim resolves symlinks in buffer names but not in the path it detects.
	if err := os.MkdirAll(home+"/bigfile-real", 0700); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(home+"/bigfile-real/big.py", []byte(strings.Repeat("value = 1\n", 200000)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home+"/bigfile-real", home+"/bigfile-link"); err != nil {
		t.Fatal(err)
	}
	// At 66 columns each numbered word occupies one wrapped line.
	var tallTable strings.Builder
	tallTable.WriteString("# Table\n\n| ID | Answer |\n| --- | --- |\n")
	for row := 1; row <= 8; row++ {
		fmt.Fprintf(&tallTable, "| %02d |", row)
		for line := 1; line <= 14; line++ {
			fmt.Fprintf(&tallTable, " T%02dX%02d%s", row, line, strings.Repeat("가", 12))
		}
		tallTable.WriteString(" |\n")
	}
	for _, probe := range []struct{ name, filename, content, marker string }{
		{"terraform", "main.tf", "terraform { required_version = \">= 1.0\" }\n", "Neovim developer smoke: OK"},
		{"python", "main.py", "def nested(value):\n    return {\"items\": [(value,)]}\n", "Python highlighting smoke: OK"},
		{"rainbow", "main.py", "", "Rainbow-delimiters smoke: OK"},
		{"bufnewfile", "brand-new.py", "", "BufNewFile indent smoke: OK"},
		{"completion", "completion.py", "", "Completion smoke: OK"},
		{"bigfile", "bigfile-link/big.py", "", "Bigfile symlink smoke: OK"},
		{"dap_layout", "debug-layout.txt", "", "DAP layout smoke: OK"},
		{"dap_focus", "debug-focus.txt", "source fixture\n", "DAP focus smoke: OK"},
		{"dap_args", "debug-args.txt", "", "DAP args smoke: OK"},
		{"window_resize", "resize.txt", "", "Window resize input smoke: OK"},
		{"markview", "wide.md", "| A | B |\n| --- | --- |\n| " + strings.Repeat("x", 210) + " | [link](https://example.org) `code` |\n" +
			"| ***한글*** | " + strings.Repeat("긴 답변 ", 10) + "|\n\nEnd\n", "Markdown table smoke: OK"},
		{"markview_scroll", "tall.md", tallTable.String(), "Markdown scrolling smoke: OK"},
		{"scrollbar", "scrollbar.txt", strings.Repeat("line\n", 250), "Scrollbar smoke: OK"},
	} {
		file := filepath.Join(home, probe.filename)
		if probe.content != "" {
			if err := testutil.WriteFile(file, []byte(probe.content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		lua := filepath.Join(root, "tests/fixtures/neovim", probe.name+"_smoke.lua")
		var result bytes.Buffer
		command := p
		command.Dir = root + "/config/shared"
		command.Out, command.Err = &result, &result
		code, err := command.Run(ctx, mise, "-C", command.Dir, "exec", "--", "nvim", "--headless", file, "+luafile "+lua, "+qa")
		if err != nil || code != 0 || !strings.Contains(result.String(), probe.marker) {
			t.Fatalf("%s probe: code=%d err=%v output=%s", probe.name, code, err, result.String())
		}
	}
	if _, err := os.Lstat(home + "/brand-new.py"); !os.IsNotExist(err) {
		t.Fatal(fmt.Errorf("BufNewFile probe created its target: %v", err))
	}
	runNeovimConfigFixtures(t, root, p, "nvim", mise)
	runNeovimDAPConsumer(t, ctx, root, home, p, op, paths, nvim, mise)
}
