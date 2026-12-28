//go:build linux

package manager

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/heihei0299/mihomo-manage/internal/system"
)

type rootedPermissionFS struct {
	system.OS
	root string
}

func (f rootedPermissionFS) path(p string) string {
	return filepath.Join(f.root, strings.TrimPrefix(p, "/"))
}
func (f rootedPermissionFS) FileExists(p string) (bool, error) {
	return f.OS.FileExists(f.path(p))
}
func (f rootedPermissionFS) ReadFile(p string) ([]byte, error) { return f.OS.ReadFile(f.path(p)) }
func (f rootedPermissionFS) WriteFile(p string, d []byte, m uint32) error {
	return f.OS.WriteFile(f.path(p), d, m)
}
func (f rootedPermissionFS) RemoveAll(p string) error { return f.OS.RemoveAll(f.path(p)) }
func (f rootedPermissionFS) Rename(a, b string) error { return f.OS.Rename(f.path(a), f.path(b)) }
func (f rootedPermissionFS) MkdirAll(p string, m uint32) error {
	return f.OS.MkdirAll(f.path(p), m)
}
func (f rootedPermissionFS) Chmod(p string, m uint32) error { return f.OS.Chmod(f.path(p), m) }
func (f rootedPermissionFS) ReadDir(p string) ([]fs.DirEntry, error) {
	return f.OS.ReadDir(f.path(p))
}

func TestConfigMigratesLegacyCredentialPermissions(t *testing.T) {
	fs := rootedPermissionFS{root: t.TempDir()}
	for _, dir := range []string{stateDir, configDir} {
		if err := os.MkdirAll(fs.path(dir), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fs.path(dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{subscriptionURLFile: "https://example.invalid/sub?token=synthetic", subscriptionSourceFile: "remote\n", subscriptionDataFile: "port: 7890\n", configYAML: "port: 7890\n", OverrideFilePath: "mode: rule\n", configYAML + ".bak.legacy": "synthetic-backup"} {
		if err := os.WriteFile(fs.path(path), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := newTestConfigManager(fs, &fakeReleaseSource{}, &passValidator{}, noopReload)
	if _, err := cfg.PreviewConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{subscriptionURLFile, subscriptionSourceFile, subscriptionDataFile, configYAML, OverrideFilePath} {
		info, err := os.Stat(fs.path(path))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("%s mode=%o", path, info.Mode().Perm())
		}
	}
	for _, path := range []string{stateDir, configDir} {
		info, err := os.Stat(fs.path(path))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0700 {
			t.Fatalf("%s mode=%o", path, info.Mode().Perm())
		}
	}
}

func TestSubscriptionCreatesPrivateCredentialFile(t *testing.T) {
	fs := rootedPermissionFS{root: t.TempDir()}
	cfg := newTestConfigManager(fs, &fakeReleaseSource{}, &passValidator{}, noopReload)
	if err := cfg.SetSubscriptionSource(context.Background(), "https://example.invalid/?token=synthetic"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(fs.path(subscriptionURLFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
}
