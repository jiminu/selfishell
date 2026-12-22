package integration_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jiminu/selfishell/internal/testutil"
)

func releaseEnv(t *testing.T, home, remote string) []string {
	t.Helper()
	osRelease := filepath.Join(home, "os-release")
	mustFS(t, testutil.WriteFile(osRelease, []byte("ID=ubuntu\n"), 0600))
	return []string{
		"SELFISHELL_RELEASE_ROOT=file://" + remote,
		"SELFISHELL_TEST_SYSTEM_NAME=Linux",
		"SELFISHELL_TEST_OS_RELEASE_FILE=" + osRelease,
		"SELFISHELL_TEST_PROC_VERSION_FILE=" + osRelease,
		"MISE_DATA_DIR=" + home + "/mise/data",
		"MISE_CACHE_DIR=" + home + "/mise/cache",
		"MISE_CONFIG_DIR=" + home + "/mise/config",
		"MISE_STATE_DIR=" + home + "/mise/state",
	}
}

func installedFixture(t *testing.T, home, version, executable string) (string, string) {
	t.Helper()
	share := filepath.Join(home, ".local/share/selfishell")
	root := filepath.Join(share, "releases", version)
	mustFS(t, os.MkdirAll(root+"/bin", 0700))
	mustFS(t, copyFile(executable, root+"/bin/selfishell"))
	mustFS(t, testutil.WriteFile(root+"/VERSION", []byte(version+"\n"), 0644))
	for _, name := range []string{"config", "packages.conf", "dependencies.conf"} {
		from, to := filepath.Join(repoRoot(), name), filepath.Join(root, name)
		if name == "config" {
			mustFS(t, copyTree(from, to))
		} else {
			mustFS(t, copyFile(from, to))
		}
	}
	mustFS(t, os.Symlink("releases/"+version, share+"/current"))
	return root, share
}

func archiveFixture(t *testing.T, remote, version, executable, marker string) {
	t.Helper()
	payload := t.TempDir()
	mustFS(t, os.MkdirAll(payload+"/bin", 0700))
	mustFS(t, copyFile(executable, payload+"/bin/selfishell"))
	mustFS(t, testutil.WriteFile(payload+"/VERSION", []byte(version+"\n"), 0644))
	for _, name := range []string{"config", "packages.conf", "dependencies.conf"} {
		from, to := filepath.Join(repoRoot(), name), filepath.Join(payload, name)
		if name == "config" {
			mustFS(t, copyTree(from, to))
		} else {
			mustFS(t, copyFile(from, to))
		}
	}
	if marker != "" {
		mustFS(t, testutil.AppendFile(payload+"/config/shared/vimrc", []byte("\n\" "+marker+"\n")))
	}
	platform := runtime.GOOS
	if platform == "darwin" {
		platform = "macos"
	}
	name := fmt.Sprintf("selfishell-%s-%s-%s.tar.gz", version, platform, runtime.GOARCH)
	dir := filepath.Join(remote, "download", "v"+version)
	mustFS(t, os.MkdirAll(dir, 0700))
	archive := filepath.Join(dir, name)
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	w := tar.NewWriter(gz)
	err := filepath.WalkDir(payload, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == payload {
			return nil
		}
		rel, err := filepath.Rel(payload, path)
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		h, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		h.Name = filepath.ToSlash(rel)
		if d.IsDir() {
			h.Name += "/"
		}
		if err := w.WriteHeader(h); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, in)
			closeErr := in.Close()
			if err != nil {
				return err
			}
			return closeErr
		}
		return nil
	})
	mustFS(t, err)
	mustFS(t, w.Close())
	mustFS(t, gz.Close())
	mustFS(t, testutil.WriteFile(archive, data.Bytes(), 0644))
	digest := sha256.Sum256(data.Bytes())
	mustFS(t, testutil.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(hex.EncodeToString(digest[:])+"  "+name+"\n"), 0644))
}

func TestGoUpdateContinuationForwardsArgumentsStreamsAndStatus(t *testing.T) {
	t.Parallel()
	cli, err := testCLI(t)
	mustFS(t, err)
	home := t.TempDir()
	root, share := installedFixture(t, home, "1.0.0", cli)
	remote := t.TempDir()
	stub := filepath.Join(t.TempDir(), "selfishell")
	mustFS(t, testutil.WriteFile(stub, []byte("#!/bin/sh\nprintf 'argv:%s\\n' \"$*\"\ncat\nprintf 'child-stderr\\n' >&2\nexit 7\n"), 0755))
	archiveFixture(t, remote, "2.0.0", stub, "")
	got, err := runCommand(home, []string{root + "/bin/selfishell", "update", "--version", "2.0.0", "--yes", "--skip-packages"}, []byte("child-input\n"), releaseEnv(t, home, remote), 20*time.Second)
	mustFS(t, err)
	if got.Status != 7 || !bytes.Contains(got.Stdout, []byte("argv:update --continue-after-cli-update --yes --skip-packages\nchild-input\n")) || !bytes.Contains(got.Stderr, []byte("child-stderr\n")) || bytes.Contains(got.Stdout, []byte("Selfishell updated:")) {
		t.Fatalf("continuation: status %d stdout %q stderr %q", got.Status, got.Stdout, got.Stderr)
	}
	current, _ := os.Readlink(share + "/current")
	if current != "releases/2.0.0" {
		t.Fatalf("wrong selected release: %s", current)
	}
}

func TestGoToGoUpdateUsesNewRootAndOfflineRollback(t *testing.T) {
	t.Parallel()
	cli, err := testCLI(t)
	mustFS(t, err)
	home := t.TempDir()
	root, share := installedFixture(t, home, "1.0.0", cli)
	remote := t.TempDir()
	archiveFixture(t, remote, "2.0.0", cli, "go-new-root")
	env := releaseEnv(t, home, remote)
	original := []byte("\" personal Vim configuration\r\n")
	vimrc := filepath.Join(home, ".config/selfishell/vim/vimrc")
	mustFS(t, os.MkdirAll(filepath.Dir(vimrc), 0700))
	mustFS(t, testutil.WriteFile(vimrc, original, 0640))
	statePath := filepath.Join(home, ".local/state/selfishell/resources/vimrc.state")
	backupPath := func() string {
		t.Helper()
		fields := strings.Split(strings.TrimSuffix(string(readBytes(t, statePath)), "\n"), "\n")
		if len(fields) != 7 || fields[5] == "-" || fields[5] == "" {
			t.Fatalf("missing original backup: %q", fields)
		}
		return fields[5]
	}
	setup, err := runCommand(home, []string{root + "/bin/selfishell", "install", "--skip-packages", "--yes"}, nil, env, 20*time.Second)
	mustFS(t, err)
	if setup.Status != 0 {
		t.Fatalf("setup: %d %q", setup.Status, setup.Stderr)
	}
	backup := backupPath()
	assertBackup := func() {
		t.Helper()
		if got := backupPath(); got != backup {
			t.Fatalf("backup path changed: %q -> %q", backup, got)
		}
		if got := readBytes(t, backup); !bytes.Equal(got, original) {
			t.Fatalf("original backup changed: %q", got)
		}
		info, err := os.Lstat(backup)
		mustFS(t, err)
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0640 {
			t.Fatalf("backup type/mode changed: %v", info.Mode())
		}
	}
	assertBackup()
	updated, err := runCommand(home, []string{root + "/bin/selfishell", "update", "--version", "2.0.0", "--yes", "--skip-packages"}, nil, env, 25*time.Second)
	mustFS(t, err)
	if updated.Status != 0 || strings.Count(string(updated.Stdout), "Selfishell updated:") != 1 {
		t.Fatalf("update: %d %q %q", updated.Status, updated.Stdout, updated.Stderr)
	}
	assertBackup()
	managed, err := os.ReadFile(home + "/.config/selfishell/vim/vimrc")
	mustFS(t, err)
	if !bytes.Contains(managed, []byte("go-new-root")) {
		t.Fatal("continuation used old configuration")
	}
	current, _ := os.Readlink(share + "/current")
	previous, _ := os.Readlink(share + "/previous")
	if current != "releases/2.0.0" || previous != "releases/1.0.0" {
		t.Fatalf("links after update: %s %s", current, previous)
	}
	status, err := runCommand(home, []string{share + "/current/bin/selfishell", "status"}, nil, env, 10*time.Second)
	mustFS(t, err)
	if !bytes.Contains(status.Stdout, []byte("Current: 2.0.0 | Rollback: 1.0.0")) {
		t.Fatalf("updated status: %q %q", status.Stdout, status.Stderr)
	}
	rolled, err := runCommand(home, []string{share + "/current/bin/selfishell", "rollback", "--yes"}, nil, append(env, "SELFISHELL_RELEASE_ROOT=file:///unavailable"), 20*time.Second)
	mustFS(t, err)
	if rolled.Status != 0 {
		t.Fatalf("rollback: %d %q %q", rolled.Status, rolled.Stdout, rolled.Stderr)
	}
	current, _ = os.Readlink(share + "/current")
	if current != "releases/1.0.0" {
		t.Fatalf("rollback changed wrong release: %s", current)
	}
	status, err = runCommand(home, []string{share + "/current/bin/selfishell", "status"}, nil, env, 10*time.Second)
	mustFS(t, err)
	if !bytes.Contains(status.Stdout, []byte("Current: 1.0.0 | Rollback: 2.0.0")) {
		t.Fatalf("rolled status: %q %q", status.Stdout, status.Stderr)
	}
	assertBackup()
	restored, err := runCommand(home, []string{share + "/current/bin/selfishell", "uninstall", "--restore", "--yes"}, nil, append(env, "SELFISHELL_RELEASE_ROOT=file:///unavailable"), 20*time.Second)
	mustFS(t, err)
	requireOK(t, restored)
	if got := readBytes(t, vimrc); !bytes.Equal(got, original) {
		t.Fatalf("restore changed original Vim bytes: %q", got)
	}
	info, err := os.Lstat(vimrc)
	mustFS(t, err)
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0640 {
		t.Fatalf("restore changed Vim type/mode: %v", info.Mode())
	}
	requireAbsent(t, backup)
	requireAbsent(t, statePath)
}

func TestDefaultUpdateWithoutSetupOnlyChangesCLI(t *testing.T) {
	t.Parallel()
	cli, err := testCLI(t)
	mustFS(t, err)
	home := t.TempDir()
	root, share := installedFixture(t, home, "1.0.0", cli)
	remote := t.TempDir()
	archiveFixture(t, remote, "2.0.0", cli, "unused-no-setup")
	got, err := runCommand(home, []string{root + "/bin/selfishell", "update", "--version", "2.0.0", "--yes"}, nil, releaseEnv(t, home, remote), 20*time.Second)
	mustFS(t, err)
	if got.Status != 0 || !bytes.Contains(got.Stdout, []byte("configuration is not installed; skipping tools and configuration")) || strings.Count(string(got.Stdout), "Selfishell updated:") != 1 {
		t.Fatalf("no setup: %d %q %q", got.Status, got.Stdout, got.Stderr)
	}
	if _, err := os.Lstat(home + "/.config/selfishell"); !os.IsNotExist(err) {
		t.Fatalf("no setup installed configuration: %v", err)
	}
	current, _ := os.Readlink(share + "/current")
	if current != "releases/2.0.0" {
		t.Fatalf("no setup release: %s", current)
	}
}

func TestContinuationPreservesTerminalOutput(t *testing.T) {
	t.Parallel()
	cli, err := testCLI(t)
	mustFS(t, err)
	home := t.TempDir()
	root, _ := installedFixture(t, home, "1.0.0", cli)
	remote := t.TempDir()
	stub := filepath.Join(t.TempDir(), "selfishell")
	mustFS(t, testutil.WriteFile(stub, []byte("#!/bin/sh\nif [ -t 1 ]; then printf 'child-stdout-is-tty\\n'; else printf 'child-lost-tty\\n'; fi\n"), 0755))
	archiveFixture(t, remote, "2.0.0", stub, "")
	got, err := capturePTYOutput(home, root+"/bin/selfishell", []string{"update", "--version", "2.0.0", "--yes"}, releaseEnv(t, home, remote))
	mustFS(t, err)
	if got.Status != 0 || !bytes.Contains(got.Stdout, []byte("child-stdout-is-tty")) || bytes.Contains(got.Stdout, []byte("child-lost-tty")) {
		t.Fatalf("tty: %d %q %q", got.Status, got.Stdout, got.Stderr)
	}
}

func TestUpdateDryRunDiscoversReleaseWithoutTemporaryFiles(t *testing.T) {
	t.Parallel()
	cli, err := testCLI(t)
	mustFS(t, err)
	home, remote := t.TempDir(), t.TempDir()
	root, share := installedFixture(t, home, "1.0.0", cli)
	// Refuse even short-lived files, including staging inside the curl wrapper.
	env := append(releaseEnv(t, home, remote), "TMPDIR="+root+"/VERSION")
	for _, fallback := range []bool{false, true} {
		if fallback {
			mustFS(t, os.Remove(remote+"/latest/download/VERSION"))
			mustFS(t, testutil.WriteFile(remote+"/tags.json", []byte(`[{"name":"v2.0.0"}]`), 0600))
			mustFS(t, os.MkdirAll(remote+"/download/v2.0.0", 0700))
			mustFS(t, testutil.WriteFile(remote+"/download/v2.0.0/VERSION", []byte("2.0.0\n"), 0600))
			env = append(env, "SELFISHELL_RELEASE_TAGS_API_URL=file://"+remote+"/tags.json")
		} else {
			mustFS(t, os.MkdirAll(remote+"/latest/download", 0700))
			mustFS(t, testutil.WriteFile(remote+"/latest/download/VERSION", []byte("2.0.0\n"), 0600))
		}
		got, err := runCommand(home, []string{root + "/bin/selfishell", "update", "--cli-only", "--dry-run"}, nil, env, 10*time.Second)
		mustFS(t, err)
		requireOK(t, got)
		requireContains(t, got.Stdout, "Would update Selfishell CLI to 2.0.0.")
		requireLink(t, share+"/current", "releases/1.0.0")
		requireAbsent(t, share+"/releases/2.0.0")
	}
}
