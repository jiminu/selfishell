package selfishell

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jiminu/selfishell/internal/process"
	"github.com/jiminu/selfishell/internal/release"
	"github.com/jiminu/selfishell/internal/testutil"
)

func releaseFixture(t *testing.T, env *process.Environment) (release.Operation, string, string) {
	t.Helper()
	home := t.TempDir()
	testutil.SetEnv(env, "HOME", home)
	share := home + "/share/selfishell"
	releases := share + "/releases"
	root := releases + "/1.0.0"
	if err := os.MkdirAll(root+"/bin", 0700); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(root+"/VERSION", []byte("1.0.0\n"), 0600)
	testutil.WriteFile(root+"/bin/selfishell", []byte("#!/bin/sh\n"), 0755)
	if err := os.Symlink("releases/1.0.0", share+"/current"); err != nil {
		t.Fatal(err)
	}
	return release.Operation{Root: root, Process: process.Process{Inherit: *env, Err: &bytes.Buffer{}}}, share, releases
}

func publishReleaseFixture(t *testing.T, env *process.Environment, version string, members ...testutil.ArchiveMember) string {
	t.Helper()
	remote := t.TempDir()
	name, err := release.ArchiveName(version)
	if err != nil {
		t.Fatal(err)
	}
	dir := remote + "/download/v" + version
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	archive := testutil.Archive(t, members...)
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(dir+"/"+name, data, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	if err := testutil.WriteFile(dir+"/SHA256SUMS", []byte(hex.EncodeToString(digest[:])+"  "+name+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	testutil.SetEnv(env, "SELFISHELL_RELEASE_ROOT", "file://"+remote)
	return dir
}

func isolatedUpdateHome(t *testing.T, env *process.Environment) string {
	t.Helper()
	home := t.TempDir()
	// A temporary Linux HOME must never inherit the host Windows profile.
	testutil.SetEnv(env, "WSL_DISTRO_NAME", "")
	for name, value := range map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": home + "/.config",
		"XDG_DATA_HOME":   home + "/.local/share",
		"XDG_STATE_HOME":  home + "/.local/state",
		"XDG_CACHE_HOME":  home + "/.cache",
		"MISE_DATA_DIR":   home + "/mise/data",
		"MISE_CACHE_DIR":  home + "/mise/cache",
		"MISE_CONFIG_DIR": home + "/mise/config",
		"MISE_STATE_DIR":  home + "/mise/state",
	} {
		testutil.SetEnv(env, name, value)
	}
	return home
}

func isolateMiseForHome(t *testing.T, env *process.Environment, home string) {
	t.Helper()
	for name, path := range map[string]string{
		"XDG_CONFIG_HOME": "/.config", "XDG_DATA_HOME": "/.local/share",
		"XDG_STATE_HOME": "/.local/state", "XDG_CACHE_HOME": "/.cache",
		"MISE_DATA_DIR": "/mise/data", "MISE_CACHE_DIR": "/mise/cache",
		"MISE_CONFIG_DIR": "/mise/config", "MISE_STATE_DIR": "/mise/state",
	} {
		testutil.SetEnv(env, name, home+path)
	}
}

func commandResult(env process.Environment, root string, args ...string) (int, string, string) {
	var out, err bytes.Buffer
	c := CLI{Env: env, Root: root, In: strings.NewReader(""), Out: &out, Err: &err}
	code := c.Run(args)
	return code, out.String(), err.String()
}

type rollbackMutationReader struct {
	mutate func()
	answer *strings.Reader
}

func (r *rollbackMutationReader) Read(p []byte) (int, error) {
	if r.mutate != nil {
		mutate := r.mutate
		r.mutate = nil
		mutate()
	}
	return r.answer.Read(p)
}

func retainedRollbackRelease(t *testing.T, releases string) {
	t.Helper()
	target := releases + "/2.0.0"
	if err := os.MkdirAll(target+"/bin", 0700); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(target+"/VERSION", []byte("2.0.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(target+"/bin/selfishell", []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateAndRollbackArguments(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root := isolatedUpdateHome(t, &env)
	for _, tc := range []struct {
		args []string
		code int
		text string
	}{
		{[]string{"update", "--help"}, 0, "left at their current version"},
		{[]string{"update", "--cli-only", "--tools-only"}, 2, "cannot be used together"},
		{[]string{"update", "--cli-only", "--continue-after-cli-update"}, 2, "cannot be used together"},
		{[]string{"update", "--continue-after-cli-update", "--cli-only"}, 2, "cannot be used together"},
		{[]string{"update", "--tools-only", "--version", "1.2.3"}, 2, "--version cannot be used"},
		{[]string{"update", "--version"}, 2, "requires a value"},
		{[]string{"update", "--version", "../escape"}, 2, "Invalid semantic version"},
		{[]string{"update", "--bogus"}, 2, "Unknown update option"},
		{[]string{"update", "--cli-only", "--version", "v1.2.3-alpha.1.x-7", "--dry-run"}, 0, "Would update Selfishell CLI to 1.2.3-alpha.1.x-7"},
		{[]string{"update", "--cli-only", "--version", "2.0.0", "--yes"}, 1, "versioned Selfishell installation"},
		{[]string{"rollback", "--help"}, 0, "Usage:"},
		{[]string{"rollback", "1.0.0", "2.0.0"}, 2, "only one version"},
		{[]string{"rollback", "../escape"}, 2, "Invalid semantic version"},
		{[]string{"rollback", ""}, 2, "Invalid semantic version"},
		{[]string{"rollback", "v"}, 2, "Invalid semantic version"},
		{[]string{"rollback", "--bogus"}, 2, "Unknown rollback option"},
	} {
		code, out, stderr := commandResult(env, root, tc.args...)
		if code != tc.code || !strings.Contains(out+stderr, tc.text) || strings.Contains(out, "Selfishell updated") {
			t.Errorf("%v: code %d, out %q, err %q", tc.args, code, out, stderr)
		}
	}
}

func TestUpdateContinuationRejectsDirectoryConfiguredMarker(t *testing.T) {
	t.Parallel()
	var env process.Environment
	home := isolatedUpdateHome(t, &env)
	root := testRelease(t)
	path := home + "/.local/state/selfishell/configured"
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := commandResult(env, root, "update", "--continue-after-cli-update", "--skip-packages", "--dry-run", "--yes")
	if code != 1 || strings.Contains(out, "skipping tools") || strings.Contains(out, "Selfishell updated") || !strings.Contains(stderr, "configured marker") {
		t.Fatalf("directory marker: %d %q %q", code, out, stderr)
	}
}

func TestUpdateUsesConfiguredMarkerPresence(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, content := range []string{"", "invalid-marker\n"} {
		t.Run("bytes-"+strconv.Itoa(len(content)), func(t *testing.T) {
			t.Parallel()
			env := env
			home := isolatedUpdateHome(t, &env)
			root := testRelease(t)
			path := home + "/.local/state/selfishell/configured"
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := testutil.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if content == "" {
				if err := os.Chmod(path, 0000); err != nil {
					t.Fatal(err)
				}
			}
			code, out, stderr := commandResult(env, root, "update", "--tools-only", "--skip-packages", "--dry-run", "--yes")
			if code != 0 || strings.Contains(out, "configuration is not installed") || !strings.Contains(out, "Tool/configuration dry run complete") {
				t.Fatalf("regular marker: %d %q %q", code, out, stderr)
			}
		})
	}
}

func TestRollbackOfflineKeepsConfigurationAndHistoryOnNoop(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, share, releases := releaseFixture(t, &env)
	home, root := env.Get("HOME"), op.Root
	isolateMiseForHome(t, &env, home)
	testutil.SetEnv(&env, "SELFISHELL_RELEASE_ROOT", "file:///unavailable")
	retainedRollbackRelease(t, releases)
	if err := os.Symlink("releases/2.0.0", share+"/previous"); err != nil {
		t.Fatal(err)
	}
	state := home + "/.local/state/selfishell/configured"
	testutil.WriteTestFile(t, state, "1\n", 0600)
	code, out, stderr := commandResult(env, root, "rollback", "v1.0.0", "--yes")
	if code != 0 || !strings.Contains(out, "already active") {
		t.Fatalf("noop: %d %q %q", code, out, stderr)
	}
	link, _ := os.Readlink(share + "/previous")
	if link != "releases/2.0.0" {
		t.Fatalf("noop rewrote previous: %s", link)
	}
	code, out, stderr = commandResult(env, root, "rollback", "--yes")
	if code != 0 || !strings.Contains(out, "rolled back to 2.0.0") {
		t.Fatalf("rollback: %d %q %q", code, out, stderr)
	}
	current, _ := os.Readlink(share + "/current")
	previous, _ := os.Readlink(share + "/previous")
	if current != "releases/2.0.0" || previous != "releases/1.0.0" {
		t.Fatalf("links: %s %s", current, previous)
	}
	code, out, stderr = commandResult(env, root, "rollback", "--yes")
	if code != 0 || !strings.Contains(out, "rolled back to 1.0.0") {
		t.Fatalf("return rollback: %d %q %q", code, out, stderr)
	}
	current, _ = os.Readlink(share + "/current")
	previous, _ = os.Readlink(share + "/previous")
	if current != "releases/1.0.0" || previous != "releases/2.0.0" {
		t.Fatalf("return links: %s %s", current, previous)
	}
	data, _ := os.ReadFile(state)
	if string(data) != "1\n" {
		t.Fatalf("configuration changed: %q", data)
	}
}

func TestRollbackToActiveAbsoluteLinkPreservesLinkIdentity(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, share, _ := releaseFixture(t, &env)
	isolateMiseForHome(t, &env, env.Get("HOME"))
	if err := os.Remove(share + "/current"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(op.Root, share+"/current"); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := commandResult(env, op.Root, "rollback", "1.0.0", "--yes")
	if code != 0 || !strings.Contains(out, "already active") {
		t.Fatalf("same directory: %d %q %q", code, out, stderr)
	}
	current, _ := os.Readlink(share + "/current")
	if current != op.Root {
		t.Fatalf("no-op rewrote link identity: %s", current)
	}
	if _, err := os.Lstat(share + "/previous"); !os.IsNotExist(err) {
		t.Fatalf("no-op created history: %v", err)
	}
}

func TestUpdateSelectionAndDryRunDoNotMutateRelease(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, share, _ := releaseFixture(t, &env)
	isolateMiseForHome(t, &env, env.Get("HOME"))
	root := op.Root
	remote := publishReleaseFixture(t, &env, "2.0.0", testutil.ArchiveMember{Name: "VERSION", Body: "2.0.0\n", Mode: 0644}, testutil.ArchiveMember{Name: "bin/selfishell", Body: "#!/bin/sh\n", Mode: 0755})
	if err := os.MkdirAll(filepath.Dir(filepath.Dir(remote))+"/latest/download", 0700); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(filepath.Dir(filepath.Dir(remote))+"/latest/download/VERSION", []byte("2.0.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := commandResult(env, root, "update", "--cli-only", "--dry-run")
	if code != 0 || !strings.Contains(out, "Would update Selfishell CLI to 2.0.0") {
		t.Fatalf("dry: %d %q %q", code, out, stderr)
	}
	link, _ := os.Readlink(share + "/current")
	if link != "releases/1.0.0" {
		t.Fatalf("dry mutated current: %s", link)
	}
	code, out, stderr = commandResult(env, root, "update", "--cli-only", "--yes")
	if code != 0 || strings.Count(out, "Selfishell updated:") != 1 {
		t.Fatalf("updated: %d %q %q", code, out, stderr)
	}
	link, _ = os.Readlink(share + "/current")
	if link != "releases/2.0.0" {
		t.Fatalf("wrong current: %s", link)
	}
	code, out, stderr = commandResult(env, share+"/releases/2.0.0", "update", "--version", "v2.0.0", "--yes")
	if code != 0 || !strings.Contains(out, "up to date") {
		t.Fatalf("noop: %d %q %q", code, out, stderr)
	}
}

func TestUpdateDryRunLabelsCurrentToolsPreview(t *testing.T) {
	t.Parallel()
	var env process.Environment
	root, home, _ := updateCleanupFixture(t, &env, false, false)
	code, out, stderr := commandResult(env, root, "update", "--version", "2.0.0", "--dry-run", "--yes")
	if code != 0 || !strings.Contains(out, "Would update Selfishell CLI to 2.0.0") || !strings.Contains(out, "Tools and configuration preview uses the running release (1.0.0)") {
		t.Fatalf("preview: %d %q %q", code, out, stderr)
	}
	if _, err := os.Lstat(home + "/mise-calls"); !os.IsNotExist(err) {
		t.Fatalf("dry-run invoked mise: %v", err)
	}
}

func TestUpdateExplicitDowngradeAndOlderLatestNoop(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, share, _ := releaseFixture(t, &env)
	isolateMiseForHome(t, &env, env.Get("HOME"))
	dir := publishReleaseFixture(t, &env, "2.0.0", testutil.ArchiveMember{Name: "VERSION", Body: "2.0.0\n", Mode: 0644}, testutil.ArchiveMember{Name: "bin/selfishell", Body: "#!/bin/sh\n", Mode: 0755})
	remote := filepath.Dir(filepath.Dir(dir))
	older := remote + "/download/v1.0.0"
	if err := os.MkdirAll(older, 0700); err != nil {
		t.Fatal(err)
	}
	name, _ := release.ArchiveName("1.0.0")
	archive := testutil.Archive(t, testutil.ArchiveMember{Name: "VERSION", Body: "1.0.0\n", Mode: 0644}, testutil.ArchiveMember{Name: "bin/selfishell", Body: "#!/bin/sh\n", Mode: 0755})
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(older+"/"+name, data, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if err := testutil.WriteFile(older+"/SHA256SUMS", []byte(hex.EncodeToString(sum[:])+"  "+name+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := commandResult(env, op.Root, "update", "--version", "2.0.0", "--cli-only", "--yes")
	if code != 0 {
		t.Fatalf("upgrade: %d %q %q", code, out, stderr)
	}
	latest := remote + "/latest/download"
	if err := os.MkdirAll(latest, 0700); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(latest+"/VERSION", []byte("1.0.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	active := share + "/releases/2.0.0"
	code, out, stderr = commandResult(env, active, "update", "--yes")
	if code != 0 || !strings.Contains(out, "newer than the latest release") {
		t.Fatalf("older latest: %d %q %q", code, out, stderr)
	}
	current, _ := os.Readlink(share + "/current")
	if current != "releases/2.0.0" {
		t.Fatalf("latest downgraded: %s", current)
	}
	code, out, stderr = commandResult(env, active, "update", "--version", "v1.0.0", "--cli-only", "--yes")
	if code != 0 || !strings.Contains(out, "2.0.0 -> 1.0.0") {
		t.Fatalf("explicit downgrade: %d %q %q", code, out, stderr)
	}
	current, _ = os.Readlink(share + "/current")
	if current != "releases/1.0.0" {
		t.Fatalf("downgrade current: %s", current)
	}
}

func TestRollbackRejectsInvalidReleasesWithoutMutation(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, tc := range []struct {
		name, path, value, version, want string
	}{
		{"wrong retained version", "releases/2.0.0/VERSION", "3.0.0\n", "v2.0.0", "Retained release not found"},
		{"occupied current", "current", "user data\n", "v2.0.0", "versioned Selfishell installation"},
		{"occupied explicit previous", "previous", "user data\n", "2.0.0", "occupied release link"},
		{"foreign explicit previous", "previous", "->/personal", "2.0.0", "foreign release link"},
		{"file previous", "previous", "user data\n", "", "/previous is not a link\n"},
		{"parent previous", "previous", "->../elsewhere", "", "Retained previous release is invalid: "},
		{"dot-dot previous", "previous", "->releases/../1.0.0", "", "Retained previous release is invalid: "},
		{"missing previous", "previous", "->releases/9.9.9", "", "Retained previous release is invalid: "},
		{"absolute previous", "previous", "->/tmp/elsewhere", "", "Retained previous release is invalid: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := env
			op, share, releases := releaseFixture(t, &env)
			isolateMiseForHome(t, &env, env.Get("HOME"))
			retainedRollbackRelease(t, releases)
			path := share + "/" + tc.path
			os.Remove(path)
			if target, ok := strings.CutPrefix(tc.value, "->"); ok {
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			} else {
				testutil.WriteTestFile(t, path, tc.value, 0600)
			}
			links := func() (s string) {
				for _, name := range []string{"/current", "/previous"} {
					link, _ := os.Readlink(share + name)
					data, _ := os.ReadFile(share + name)
					s += name + " -> " + link + " " + string(data) + "\n"
				}
				return s
			}
			before := links()
			args := []string{"rollback", "--yes"}
			if tc.version != "" {
				args = append(args, tc.version)
			}
			code, out, stderr := commandResult(env, op.Root, args...)
			if code != 1 || out != "" || !strings.Contains(stderr, tc.want) {
				t.Fatalf("%d %q %q", code, out, stderr)
			}
			if after := links(); after != before {
				t.Fatalf("rollback changed release links:\n%s\n%s", before, after)
			}
		})
	}
}

func TestReleaseInstallActivationFailureDoesNotClaimSuccess(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, share, releases := releaseFixture(t, &env)
	isolateMiseForHome(t, &env, env.Get("HOME"))
	publishReleaseFixture(t, &env, "2.0.0", testutil.ArchiveMember{Name: "VERSION", Body: "2.0.0\n", Mode: 0644}, testutil.ArchiveMember{Name: "bin/selfishell", Body: "#!/bin/sh\n", Mode: 0755})
	op.Process.Inherit = env
	if err := os.Chmod(share, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(share, 0700)
	if _, err := op.Install(context.Background(), "2.0.0"); err == nil {
		t.Fatal("reported activation success without write access")
	}
	current, _ := os.Readlink(share + "/current")
	if current != "releases/1.0.0" {
		t.Fatalf("current changed: %s", current)
	}
	if _, err := os.Stat(releases + "/2.0.0/bin/selfishell"); err != nil {
		t.Fatalf("promoted release cannot be reused: %v", err)
	}
	code, out, stderr := commandResult(env, op.Root, "update", "--cli-only", "--version", "2.0.0", "--yes")
	if code == 0 || strings.Contains(out, "Selfishell updated") || stderr == "" {
		t.Fatalf("CLI claimed failed activation: code %d, stdout %q, stderr %q", code, out, stderr)
	}
	if err := os.Chmod(share, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := op.Install(context.Background(), "2.0.0"); err != nil {
		t.Fatalf("activation retry: %v", err)
	}
	current, _ = os.Readlink(share + "/current")
	previous, _ := os.Readlink(share + "/previous")
	if current != "releases/2.0.0" || previous != "releases/1.0.0" {
		t.Fatalf("retry links: %q, %q", current, previous)
	}
}

func TestRollbackRestoresPreviousWhenCurrentActivationFails(t *testing.T) {
	t.Parallel()
	var env process.Environment
	op, share, releases := releaseFixture(t, &env)
	isolateMiseForHome(t, &env, env.Get("HOME"))
	retainedRollbackRelease(t, releases)
	if err := os.Symlink("releases/2.0.0", share+"/previous"); err != nil {
		t.Fatal(err)
	}
	testutil.SetEnv(&env, "SELFISHELL_TEST_TTY", "1")
	reader := &rollbackMutationReader{answer: strings.NewReader("y\n"), mutate: func() {
		if err := os.Remove(share + "/current"); err != nil {
			t.Fatal(err)
		}
		if err := testutil.WriteFile(share+"/current", []byte("user data\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}}
	var out, stderr bytes.Buffer
	code := (CLI{Env: env, Root: op.Root, In: reader, Out: &out, Err: &stderr}).Run([]string{"rollback", "2.0.0"})
	if code != 1 || strings.Contains(out.String(), "rolled back") || stderr.Len() == 0 {
		t.Fatalf("failed activation: %d %q %q", code, out.String(), stderr.String())
	}
	if data, err := os.ReadFile(share + "/current"); err != nil || string(data) != "user data\n" {
		t.Fatalf("current user file changed: %q, %v", data, err)
	}
	if previous, err := os.Readlink(share + "/previous"); err != nil || previous != "releases/2.0.0" {
		t.Fatalf("previous not restored: %q, %v", previous, err)
	}
}

func TestToolsOnlySkipPackagesAppliesConfigurationWithoutInstallFinalization(t *testing.T) {
	t.Parallel()
	var env process.Environment
	home := isolatedUpdateHome(t, &env)
	root := testRelease(t)
	testutil.SetEnv(&env, "SELFISHELL_TEST_SYSTEM_NAME", "Darwin")
	testutil.SetEnv(&env, "SHELL", "/bin/zsh")
	state := home + "/.local/state/selfishell"
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(state+"/configured", []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tools := t.TempDir()
	log := tools + "/calls"
	for _, name := range []string{"mise", "brew", "chsh", "curl"} {
		if err := testutil.WriteFile(tools+"/"+name, []byte("#!/bin/sh\nprintf '%s\\n' \"$0 $*\" >> \"$SELFISHELL_TEST_CALLS\"\nexit 91\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	testutil.SetEnv(&env, "PATH", tools+":/usr/bin:/bin")
	testutil.SetEnv(&env, "SELFISHELL_TEST_CALLS", log)
	code, out, stderr := commandResult(env, root, "update", "--tools-only", "--skip-packages", "--yes")
	if code != 0 || !strings.Contains(out, "Selfishell tools and configuration synchronized") {
		t.Fatalf("config: %d %q %q", code, out, stderr)
	}
	if _, err := os.Stat(home + "/.config/selfishell/vim/vimrc"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(home + "/.config/mise/config.toml"); !os.IsNotExist(err) {
		t.Fatalf("created global mise config: %v", err)
	}
	if _, err := os.Lstat(state + "/ghostty"); !os.IsNotExist(err) {
		t.Fatalf("created Ghostty marker: %v", err)
	}
	if _, err := os.Lstat(home + "/.config/ghostty/config.ghostty"); !os.IsNotExist(err) {
		t.Fatalf("Ghostty selected without saved choice: %v", err)
	}
	data, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(data), "mise trust") || strings.Contains(string(data), "prune") {
		t.Fatalf("calls: %q %v", data, err)
	}
}

func TestToolsOnlyDryRunLeavesHomeAndMiseUntouched(t *testing.T) {
	t.Parallel()
	var env process.Environment
	home := isolatedUpdateHome(t, &env)
	root := testRelease(t)
	testutil.SetEnv(&env, "SELFISHELL_TEST_SYSTEM_NAME", "Linux")
	osRelease := home + "/os-release"
	if err := testutil.WriteFile(osRelease, []byte("ID=ubuntu\n"), 0600); err != nil {
		t.Fatal(err)
	}
	testutil.SetEnv(&env, "SELFISHELL_TEST_OS_RELEASE_FILE", osRelease)
	state := home + "/.local/state/selfishell"
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(state+"/configured", []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	tools := t.TempDir()
	calls := tools + "/calls"
	for _, name := range []string{"git", "mise", "brew", "nvim", "zsh", "dpkg-query", "apt-get", "apt-cache", "sudo", "curl"} {
		testutil.WriteTestFile(t, tools+"/"+name, "#!/bin/sh\nprintf '%s\\n' \"$0 $*\" >> \""+calls+"\"\nexit 91\n", 0700)
	}
	testutil.SetEnv(&env, "PATH", tools+":/usr/bin:/bin")
	code, out, stderr := commandResult(env, root, "update", "--tools-only", "--dry-run")
	if code != 0 || !strings.Contains(out, "Would install required apt packages") || !strings.Contains(out, "git") || !strings.Contains(out, "Would sync declared Neovim plugins") || !strings.Contains(out, "Would prune unused mise versions") {
		t.Fatalf("dry: %d %q %q", code, out, stderr)
	}
	testutil.SetEnv(&env, "SELFISHELL_TEST_SYSTEM_NAME", "Darwin")
	code, out, stderr = commandResult(env, root, "update", "--tools-only", "--dry-run")
	if code != 0 || !strings.Contains(out, "Would install required Homebrew formula") || !strings.Contains(out, "Would install optional Homebrew cask") {
		t.Fatalf("macOS dry: %d %q %q", code, out, stderr)
	}
	if _, err := os.Stat(calls); !os.IsNotExist(err) {
		t.Fatalf("dry run started tools: %q", testutil.ReadTestFile(t, calls))
	}
	after, err := os.ReadDir(home)
	if err != nil || len(after) != len(before) {
		t.Fatalf("dry top-level mutation: %v %v", after, err)
	}
	if _, err := os.Lstat(home + "/.config/selfishell"); !os.IsNotExist(err) {
		t.Fatalf("dry config mutation: %v", err)
	}
}

func TestToolsOnlyPreflightRejectsChangedManagedFileBeforePackageWork(t *testing.T) {
	t.Parallel()
	var env process.Environment
	home := isolatedUpdateHome(t, &env)
	root := t.TempDir()
	copy := exec.Command("cp", "-R", testRelease(t)+"/config", root+"/config")
	if output, err := copy.CombinedOutput(); err != nil {
		t.Fatalf("copy fixture: %v %s", err, output)
	}
	for _, name := range []string{"packages.conf", "dependencies.conf"} {
		if err := os.Symlink(testRelease(t)+"/"+name, root+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	testutil.SetEnv(&env, "SELFISHELL_TEST_SYSTEM_NAME", "Darwin")
	testutil.SetEnv(&env, "SHELL", "/bin/zsh")
	code, _, stderr := commandResult(env, root, "install", "--skip-packages", "--yes")
	if code != 0 {
		t.Fatalf("install: %s", stderr)
	}
	target := home + "/.config/selfishell/vim/vimrc"
	if err := testutil.WriteFile(target, []byte("personal data\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state := home + "/.local/state/selfishell/resources/vimrc.state"
	before, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	earlier := home + "/.config/selfishell/zsh/runtime.zsh"
	earlierBefore, err := os.ReadFile(earlier)
	if err != nil {
		t.Fatal(err)
	}
	source := root + "/config/shared/zsh/runtime.zsh"
	if err := testutil.AppendFile(source, []byte("\n# new approved runtime\n")); err != nil {
		t.Fatal(err)
	}
	tools := t.TempDir()
	log := tools + "/calls"
	if err := testutil.WriteFile(tools+"/brew", []byte("#!/bin/sh\nprintf invoked >> \"$SELFISHELL_TEST_CALLS\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	testutil.SetEnv(&env, "PATH", tools+":/usr/bin:/bin")
	testutil.SetEnv(&env, "SELFISHELL_TEST_CALLS", log)
	code, out, stderr := commandResult(env, root, "update", "--tools-only", "--yes")
	if code != 1 || strings.Contains(out, "synchronized") || !strings.Contains(stderr, "Managed file was modified") {
		t.Fatalf("conflict: %d %q %q", code, out, stderr)
	}
	got, _ := os.ReadFile(target)
	stateAfter, _ := os.ReadFile(state)
	if string(got) != "personal data\n" || !bytes.Equal(before, stateAfter) {
		t.Fatalf("conflict changed user data/state")
	}
	earlierAfter, err := os.ReadFile(earlier)
	if err != nil || !bytes.Equal(earlierBefore, earlierAfter) {
		t.Fatalf("late conflict changed earlier file: %q %v", earlierAfter, err)
	}
	newSource, err := os.ReadFile(source)
	if err != nil || bytes.Equal(earlierBefore, newSource) {
		t.Fatalf("approved source did not change in fixture: %v", err)
	}
	if _, err := os.Lstat(home + "/.local/state/selfishell/backups"); !os.IsNotExist(err) {
		t.Fatalf("late conflict created backup: %v", err)
	}
	if _, err := os.Lstat(log); !os.IsNotExist(err) {
		t.Fatal("package work ran before preflight")
	}
}

func TestUpdateAsksConflictBeforeFailingPackageOperation(t *testing.T) {
	t.Parallel()
	var env process.Environment
	home := isolatedUpdateHome(t, &env)
	root := testRelease(t)
	testutil.SetEnv(&env, "SELFISHELL_TEST_SYSTEM_NAME", "Darwin")
	testutil.SetEnv(&env, "SHELL", "/bin/zsh")
	if code, _, stderr := commandResult(env, root, "install", "--skip-packages", "--yes"); code != 0 {
		t.Fatal(stderr)
	}
	target := home + "/.config/selfishell/zsh/completion.zsh"
	if err := testutil.WriteFile(target, []byte("personal completion\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := home + "/brew-called"
	if err := testutil.WriteFile(bin+"/brew", []byte("#!/bin/sh\nprintf called > \"$SELFISHELL_TEST_BREW_CALLS\"\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	testutil.SetEnv(&env, "SELFISHELL_TEST_BREW_CALLS", log)
	testutil.SetEnv(&env, "PATH", bin+":/usr/bin:/bin")
	testutil.SetEnv(&env, "SELFISHELL_TEST_TTY", "1")
	var out, stderr bytes.Buffer
	code := (CLI{Env: env, Root: root, In: strings.NewReader("n\n"), Out: &out, Err: &stderr}).Run([]string{"update", "--tools-only"})
	if code == 0 || !strings.Contains(out.String(), "Managed file was modified") || strings.Contains(out.String(), "synchronized") {
		t.Fatalf("prompt/package order: %d %q %q", code, out.String(), stderr.String())
	}
	if _, err := os.Stat(log); err != nil {
		t.Fatalf("package fake did not fail after prompt: %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "personal completion\n" {
		t.Fatalf("conflict changed: %q %v", data, err)
	}
}

func TestToolsOnlyCancelledBeforeConfigurationHasNoEffects(t *testing.T) {
	t.Parallel()
	var env process.Environment
	home := isolatedUpdateHome(t, &env)
	root := testRelease(t)
	testutil.SetEnv(&env, "SELFISHELL_TEST_SYSTEM_NAME", "Darwin")
	state := home + "/.local/state/selfishell"
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(state+"/configured", []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, stderr bytes.Buffer
	code := (CLI{Env: env, Root: root, Context: ctx, In: strings.NewReader(""), Out: &out, Err: &stderr}).Run([]string{"update", "--tools-only", "--skip-packages", "--yes"})
	if code != 1 || !strings.Contains(stderr.String(), "context canceled") {
		t.Fatalf("cancel: %d %q %q", code, out.String(), stderr.String())
	}
	if _, err := os.Lstat(home + "/.config/selfishell"); !os.IsNotExist(err) {
		t.Fatalf("cancel applied configuration: %v", err)
	}
}

func updateCleanupFixture(t *testing.T, env *process.Environment, optional, failPrune bool) (string, string, string) {
	t.Helper()
	_, paths, initialRoot, manifest, home, _ := neovimFixture(t, env)
	share := home + "/.local/share/selfishell"
	root := share + "/releases/1.0.0"
	if err := os.MkdirAll(filepath.Dir(root), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(initialRoot, root); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(root + "/config"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(testRelease(t)+"/config", root+"/config"); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(root+"/VERSION", []byte("1.0.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root+"/bin", 0700); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(root+"/bin/selfishell", []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("releases/1.0.0", share+"/current"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(manifest, root+"/dependencies.conf"); err != nil {
		t.Fatal(err)
	}
	packages := "package all required mise node\n"
	if optional {
		packages += "package ubuntu optional apt fixture-optional\n"
	}
	if err := testutil.WriteFile(root+"/packages.conf", []byte(packages), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.State, 0700); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(paths.State+"/configured", []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bin := home + "/bin"
	mise := `#!/bin/sh
printf '%s\n' "$*" >> "$HOME/mise-calls"
case "$*" in
  *'settings get ignored_config_paths') printf '[]\n' ;;
  *'config ls --tracked-configs') printf '%s/config/shared/mise.toml\n' "$SELFISHELL_TEST_RELEASE_ROOT" ;;
  *'which nvim') exit 1 ;;
  *' exec -- '*) while [ "$1" != "--" ]; do shift; done; shift; exec "$@" ;;
  *'prune --tools --yes'*) exit "${FAIL_PRUNE:-0}" ;;
esac
`
	if err := testutil.WriteFile(bin+"/mise", []byte(mise), 0755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"dpkg-query": "#!/bin/sh\nexit 1\n",
		"apt-get":    "#!/bin/sh\nexit 0\n",
		"apt-cache":  "#!/bin/sh\nexit 1\n",
		"sudo":       "#!/bin/sh\nexec \"$@\"\n",
	} {
		if err := testutil.WriteFile(bin+"/"+name, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	osRelease := home + "/os-release"
	if err := testutil.WriteFile(osRelease, []byte("ID=ubuntu\n"), 0600); err != nil {
		t.Fatal(err)
	}
	testutil.SetEnv(env, "SELFISHELL_TEST_SYSTEM_NAME", "Linux")
	testutil.SetEnv(env, "SELFISHELL_TEST_OS_RELEASE_FILE", osRelease)
	testutil.SetEnv(env, "SELFISHELL_TEST_RELEASE_ROOT", root)
	testutil.SetEnv(env, "SHELL", "/bin/zsh")
	testutil.SetEnv(env, "PATH", bin+":/usr/bin:/bin")
	testutil.SetEnv(env, "MISE_IGNORED_CONFIG_PATHS", "")
	if failPrune {
		testutil.SetEnv(env, "FAIL_PRUNE", "9")
	} else {
		testutil.SetEnv(env, "FAIL_PRUNE", "0")
	}
	return root, home, home + "/mise-calls"
}

func TestUpdatePrunesOnlyAfterCompleteToolsAndEditor(t *testing.T) {
	t.Parallel()
	var env process.Environment
	const plugin = "/data/nvim/lazy/lazy-source"
	nvim := func(script string, replace bool) func(*testing.T, string) {
		return func(t *testing.T, home string) {
			body := script
			if !replace {
				body = testutil.ReadTestFile(t, home+"/bin/nvim") + script
			}
			testutil.WriteTestFile(t, home+"/bin/nvim", body, 0755)
		}
	}
	for _, tc := range []struct {
		name                  string
		optional, failPrune   bool
		setup                 func(*testing.T, string)
		cancel, failed, prune bool
		stderr                string
		check                 func(t *testing.T, home, stderr string)
	}{
		{name: "complete", prune: true, check: func(t *testing.T, home, _ string) {
			if data, err := os.ReadFile(home + "/nvim.log"); err != nil || !strings.Contains(string(data), "mason-registry") {
				t.Fatalf("default LSP update did not run before cleanup: %q %v", data, err)
			}
		}},
		{name: "optional failure", optional: true, stderr: "Skipped optional packages"},
		{name: "cleanup failure", failPrune: true, prune: true, stderr: "Could not prune unused mise versions"},
		{name: "editor failure", failed: true, setup: nvim("#!/bin/sh\nexit 9\n", true)},
		{name: "LSP failure", failed: true, stderr: "LSP install failed",
			setup: nvim("case \"$*\" in *mason-registry*) printf 'LSP install failed\\n' >&2; exit 9 ;; esac\n", false)},
		{name: "LSP cancel", failed: true, cancel: true, stderr: "context canceled",
			setup: nvim("case \"$*\" in *mason-registry*) printf started > \"$HOME/lsp-started\"; exec sleep 30 ;; esac\n", false)},
		{name: "dirty plugin", failed: true, stderr: "Neovim plugin checkout was modified; preserving it: ",
			setup: func(t *testing.T, home string) {
				testutil.GitCommand(t, home, "clone", "-q", home+"/lazy-source", home+plugin)
				testutil.WriteTestFile(t, home+plugin+"/init.lua", "local edit\n", 0600)
			},
			check: func(t *testing.T, home, stderr string) {
				if !strings.Contains(stderr, home+plugin+".") || testutil.ReadTestFile(t, home+plugin+"/init.lua") != "local edit\n" {
					t.Fatalf("dirty plugin was not preserved: %q", stderr)
				}
				if _, err := os.Stat(home + "/nvim.log"); !os.IsNotExist(err) {
					t.Fatalf("ran Neovim after a dirty plugin: %v", err)
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, log := updateCleanupFixture(t, &env, tc.optional, tc.failPrune)
			if tc.setup != nil {
				tc.setup(t, home)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var stdout, errors bytes.Buffer
			done := make(chan int, 1)
			go func() {
				done <- (CLI{Env: env, Root: root, Context: ctx, Out: &stdout, Err: &errors}).Run([]string{"update", "--tools-only", "--yes"})
			}()
			if tc.cancel {
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					if _, err := os.Stat(home + "/lsp-started"); err == nil {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				cancel()
				if _, err := os.Stat(home + "/lsp-started"); err != nil {
					<-done
					t.Fatalf("LSP phase did not start: %v", err)
				}
			}
			var code int
			select {
			case code = <-done:
			case <-time.After(10 * time.Second):
				cancel()
				<-done
				t.Fatal("update did not stop")
			}
			out, stderr := stdout.String(), errors.String()
			if (code != 0) != tc.failed || strings.Contains(out, "synchronized") == tc.failed || !strings.Contains(stderr, tc.stderr) {
				t.Fatalf("update: %d %q %q", code, out, stderr)
			}
			if tc.failed && (strings.Count(stderr, "selfishell update --tools-only") != 1 || !strings.Contains(stderr, "retry with: selfishell update --tools-only\n")) {
				t.Fatalf("expected one retry hint: %q", stderr)
			}
			if tc.optional && !strings.Contains(stderr, "Skipping mise cleanup") {
				t.Fatalf("optional failure did not explain skipped cleanup: %q", stderr)
			}
			calls, _ := os.ReadFile(log)
			if strings.Contains(string(calls), "prune --tools --yes node") != tc.prune || !tc.prune && strings.Contains(string(calls), "prune --tools") {
				t.Fatalf("prune calls: %q", calls)
			}
			if tc.check != nil {
				tc.check(t, home, stderr)
			}
		})
	}
}

func TestUpdateModesSkipLSP(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, args := range [][]string{
		{"--cli-only", "--version", "1.0.0"},
		{"--version", "1.0.0"},
		{"--tools-only", "--skip-packages"},
		{"--tools-only", "--dry-run"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			env := env
			root, home, _ := updateCleanupFixture(t, &env, false, false)
			code, out, stderr := commandResult(env, root, append([]string{"update", "--yes"}, args...)...)
			if code != 0 {
				t.Fatalf("update: %d %q %q", code, out, stderr)
			}
			if _, err := os.Stat(home + "/nvim.log"); !os.IsNotExist(err) {
				t.Fatalf("mode invoked Neovim: %v", err)
			}
			if args[len(args)-1] == "--dry-run" && !strings.Contains(out, "Would update default Neovim LSP servers") {
				t.Fatalf("dry run omitted LSP scope: %q", out)
			}
		})
	}
}

func TestUpdatePreflightsUserBlocksAndSavedGhosttyBeforeAnyWrite(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, tc := range []struct{ name, platform, target, kind string }{
		{"zshenv-link", "ubuntu", ".zshenv", "link"},
		{"ghostty-link", "macos", ".config/ghostty/config.ghostty", "link"},
		{"ghostty-directory", "macos", ".config/ghostty/config.ghostty", "directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := env
			home := isolatedUpdateHome(t, &env)
			root := testRelease(t)
			testutil.SetEnv(&env, "SHELL", "/bin/zsh")
			if tc.platform == "macos" {
				testutil.SetEnv(&env, "SELFISHELL_TEST_SYSTEM_NAME", "Darwin")
			} else {
				testutil.SetEnv(&env, "SELFISHELL_TEST_SYSTEM_NAME", "Linux")
				osRelease := home + "/os-release"
				if err := testutil.WriteFile(osRelease, []byte("ID=ubuntu\n"), 0600); err != nil {
					t.Fatal(err)
				}
				testutil.SetEnv(&env, "SELFISHELL_TEST_OS_RELEASE_FILE", osRelease)
			}
			code, _, stderr := commandResult(env, root, "install", "--skip-packages", "--yes")
			if code != 0 {
				t.Fatalf("setup: %s", stderr)
			}
			target := home + "/" + tc.target
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			if tc.kind == "link" {
				foreign := home + "/foreign-" + tc.name
				if err := testutil.WriteFile(foreign, []byte("personal\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(foreign, target); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.MkdirAll(target+"/keep", 0700); err != nil {
					t.Fatal(err)
				}
			}
			zshBefore, _ := os.ReadFile(home + "/.zshrc")
			state := home + "/.local/state/selfishell/resources/vimrc.state"
			stateBefore, _ := os.ReadFile(state)
			cache := home + "/.cache/selfishell/zoxide-init.zsh"
			if err := os.MkdirAll(filepath.Dir(cache), 0700); err != nil {
				t.Fatal(err)
			}
			if err := testutil.WriteFile(cache, []byte("stale"), 0600); err != nil {
				t.Fatal(err)
			}
			code, out, stderr := commandResult(env, root, "update", "--tools-only", "--skip-packages", "--yes")
			if code != 1 || strings.Contains(out, "synchronized") || stderr == "" {
				t.Fatalf("preflight: %d %q %q", code, out, stderr)
			}
			info, err := os.Lstat(target)
			if err != nil {
				t.Fatal(err)
			}
			if tc.kind == "link" && info.Mode()&os.ModeSymlink == 0 || tc.kind == "directory" && !info.IsDir() {
				t.Fatal("foreign path replaced")
			}
			zshAfter, _ := os.ReadFile(home + "/.zshrc")
			stateAfter, _ := os.ReadFile(state)
			if !bytes.Equal(zshBefore, zshAfter) || !bytes.Equal(stateBefore, stateAfter) {
				t.Fatal("preflight mutated unrelated resource")
			}
			if data, err := os.ReadFile(cache); err != nil || string(data) != "stale" {
				t.Fatal("preflight cleared cache")
			}
		})
	}
}

func TestToolsUpdateDoesNotAskForUnmodifiedConfiguration(t *testing.T) {
	t.Parallel()
	var env process.Environment
	for _, tc := range []struct {
		name        string
		interactive bool
		newDefaults bool
	}{
		{"unchanged-interactive", true, false},
		{"unchanged-noninteractive", false, false},
		{"new-defaults-interactive", true, true},
		{"new-defaults-noninteractive", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := env
			root, paths := compactDiagnosticFixture(t, &env, "ubuntu", false)
			tty := ""
			if tc.interactive {
				tty = "1"
			}
			testutil.SetEnv(&env, "SELFISHELL_TEST_TTY", tty)
			state := blockState(t, paths, "zsh-common")
			source := root + "/config/shared/zsh/common.zsh"
			want := blockRead(t, source)
			if tc.newDefaults {
				want = append(want, []byte("\n# updated release defaults\n")...)
				blockWrite(t, source, want)
			}
			code, out, stderr := blockRun(t, env, root, "", "update", "--tools-only", "--skip-packages")
			if code != 0 || stderr != "" || !strings.Contains(out, "Selfishell tools and configuration synchronized.") || strings.Contains(out, "[y/N]") {
				t.Fatalf("unmodified configuration: code=%d out=%q errors=%q", code, out, stderr)
			}
			blockEqual(t, state.Target, want)
			if _, err := os.Lstat(paths.State + "/backups"); !os.IsNotExist(err) {
				t.Fatalf("unmodified configuration required a conflict backup: %v", err)
			}
		})
	}
}
