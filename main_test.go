//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/heihei0299/mihomo-manage/internal/cli"
	"github.com/heihei0299/mihomo-manage/internal/manager"
)

// captureStderr redirects os.Stderr during fn and returns what was written.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("creating pipe: %v", err)
	}
	os.Stderr = w
	defer func() { os.Stderr = old }()
	fn()
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out)
}

// stubConfig is the minimal ConfigManager used by composition-root tests.
type stubConfig struct {
	updateCalled bool
}

func (m *stubConfig) SetSubscriptionSource(ctx context.Context, source string) error {
	return nil
}

func (m *stubConfig) PreviewConfig(ctx context.Context) (string, error) { return "", nil }

func (m *stubConfig) UpdateConfig(ctx context.Context) error {
	m.updateCalled = true
	return nil
}

func (m *stubConfig) FetchSubscription(ctx context.Context) (bool, error) { return true, nil }

func (m *stubConfig) ApplyConfig(ctx context.Context) error {
	m.updateCalled = true
	return nil
}

func (m *stubConfig) ValidateConfig(ctx context.Context) error { return nil }

func (m *stubConfig) LastConfigApply(ctx context.Context) (manager.ConfigApplyStatus, error) {
	return manager.ConfigApplyStatus{}, nil
}

func (m *stubConfig) AdoptConfig(ctx context.Context, force bool) (manager.AdoptReport, error) {
	return manager.AdoptReport{}, nil
}

func TestTUIConfigWarningsDoNotWriteToStderr(t *testing.T) {
	var stderr bytes.Buffer
	configWarningSink(true, &stderr)("migration warning")
	if stderr.Len() != 0 {
		t.Fatalf("TUI warning sink wrote to stderr: %q", stderr.String())
	}

	configWarningSink(false, &stderr)("migration warning")
	if !strings.Contains(stderr.String(), "warning: migration warning") {
		t.Fatalf("CLI warning sink output = %q, want warning", stderr.String())
	}
}

func TestHelpAndVersionExitBeforeRuntimeSetup(t *testing.T) {
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()

	for _, arg := range []string{"--help", "--version"} {
		t.Run(arg, func(t *testing.T) {
			os.Args = []string{"mihomo-manager", arg}
			main()
		})
	}
}

func TestConfigOverrideEditOpensOverrideFile(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "editor-log")
	script := filepath.Join(t.TempDir(), "fake-editor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$1\" >> \"$EDITOR_LOG\"\n"), 0o755); err != nil {
		t.Fatalf("writing editor script: %v", err)
	}
	t.Setenv("EDITOR", script)
	t.Setenv("EDITOR_LOG", logPath)

	// The command opens the real override path. A non-root run cannot read a
	// root-owned 0600 file, so skip that unreachable case; otherwise the fake
	// editor is a no-op and the result depends on whether the file exists and
	// has content.
	before, readErr := os.ReadFile(manager.OverrideFilePath)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Skipf("real override path is not readable: %v", readErr)
	}

	cfg := &stubConfig{}
	code := handleConfigCommand(&cli.Handler{}, cfg, context.Background(), []string{"override", "edit"})

	want := 1 // absent or empty file cannot produce an editor result
	if readErr == nil && strings.TrimSpace(string(before)) != "" {
		want = 0 // an unchanged readable file is a successful no-op
	}
	if code != want {
		t.Errorf("exit code = %d, want %d", code, want)
	}
	if cfg.updateCalled {
		t.Error("UpdateConfig must not be called for an unchanged editor result")
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("editor log not written: %v", err)
	}
	if strings.TrimSpace(string(data)) != manager.OverrideFilePath {
		t.Errorf("editor should open %s, got %q", manager.OverrideFilePath, string(data))
	}
}

func TestConfigOverrideEditSupportsEditorArguments(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-editor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n[ \"$1\" = \"--wait\" ] || exit 7\nprintf 'mode: rule\\n' > \"$2\"\n"), 0o755); err != nil {
		t.Fatalf("writing editor script: %v", err)
	}
	t.Setenv("EDITOR", script+" --wait")
	path := filepath.Join(t.TempDir(), "override.yaml")
	cfg := &stubConfig{}

	if code := cliEditFile(cfg, path, []string{"edit"}); code != 0 {
		t.Fatalf("exit code = %d, want success", code)
	}
	if !cfg.updateCalled {
		t.Fatal("UpdateConfig should be called after a non-empty editor result")
	}
}

func TestConfigOverrideEditUnchangedResultDoesNotUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "override.yaml")
	if err := os.WriteFile(path, []byte("mode: rule\n"), 0o644); err != nil {
		t.Fatalf("writing existing override: %v", err)
	}
	script := filepath.Join(t.TempDir(), "unchanged-editor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("writing editor script: %v", err)
	}
	t.Setenv("EDITOR", script)
	cfg := &stubConfig{}

	if code := cliEditFile(cfg, path, []string{"edit"}); code != 0 {
		t.Fatalf("exit code = %d, want success for unchanged content", code)
	}
	if cfg.updateCalled {
		t.Fatal("UpdateConfig must not be called when editor leaves content unchanged")
	}
}

func TestConfigOverrideEditEmptyResultDoesNotUpdate(t *testing.T) {
	script := filepath.Join(t.TempDir(), "empty-editor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n: > \"$1\"\n"), 0o755); err != nil {
		t.Fatalf("writing editor script: %v", err)
	}
	t.Setenv("EDITOR", script)
	path := filepath.Join(t.TempDir(), "override.yaml")
	cfg := &stubConfig{}

	if code := cliEditFile(cfg, path, []string{"edit"}); code != 1 {
		t.Fatalf("exit code = %d, want failure", code)
	}
	if cfg.updateCalled {
		t.Fatal("UpdateConfig must not be called for empty editor result")
	}
}

func TestCLILogsForOSReturnsTypedUnsupportedError(t *testing.T) {
	err := runCLILogsForOS("darwin", nil)
	var unsupported manager.UnsupportedPlatformError
	if !errors.As(err, &unsupported) {
		t.Fatalf("error = %v, want UnsupportedPlatformError", err)
	}
	if unsupported.Feature != "logs" || unsupported.GOOS != "darwin" {
		t.Fatalf("unsupported error = %+v", unsupported)
	}
}

func TestCLILogsRejectsUnsupportedPlatform(t *testing.T) {
	var code int
	errOut := captureStderr(t, func() {
		code = cliLogsForOS("darwin", nil)
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want failure", code)
	}
	if !strings.Contains(errOut, "unsupported logs platform: darwin") {
		t.Fatalf("stderr = %q, want typed unsupported diagnostic", errOut)
	}
}

func TestConfigTemplateCommandDeprecated(t *testing.T) {
	cfg := &stubConfig{}
	var code int
	errOut := captureStderr(t, func() {
		code = handleConfigCommand(&cli.Handler{}, cfg, context.Background(), []string{"template", "edit"})
	})

	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(errOut, "config override edit") {
		t.Errorf("stderr should guide to 'config override edit', got %q", errOut)
	}
	if cfg.updateCalled {
		t.Error("UpdateConfig should not be called for deprecated 'config template' command")
	}
}

func TestLegacyTemplateCommandDeprecated(t *testing.T) {
	var code int
	errOut := captureStderr(t, func() {
		code = handleLegacyTemplate()
	})

	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(errOut, "config override edit") {
		t.Errorf("stderr should guide to 'config override edit', got %q", errOut)
	}
}

func TestUsageTextNoTemplate(t *testing.T) {
	text := usageText()
	for _, forbidden := range []string{"config template", "template edit", "config-template"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("usage should not contain %q, got %q", forbidden, text)
		}
	}
}

func TestConfigRulesDeprecationUsesOverrideName(t *testing.T) {
	t.Setenv("EDITOR", "/bin/true")
	cfg := &stubConfig{}
	errOut := captureStderr(t, func() {
		handleConfigCommand(&cli.Handler{}, cfg, context.Background(), []string{"rules", "edit"})
	})
	if strings.Contains(errOut, "config-template") {
		t.Errorf("rules deprecation message should not mention config-template, got %q", errOut)
	}
}

func TestSudoArgsUsesResolvedExecutable(t *testing.T) {
	got := sudoArgs("/home/user/.local/bin/mihomo-manager", nil, []string{"mihomo-manager", "status"})
	want := []string{"/home/user/.local/bin/mihomo-manager", "status"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("sudoArgs = %v, want %v", got, want)
	}

	fallback := sudoArgs("", errors.New("unavailable"), []string{"mihomo-manager", "status"})
	if len(fallback) != 2 || fallback[0] != "mihomo-manager" || fallback[1] != "status" {
		t.Fatalf("sudoArgs fallback = %v, want [mihomo-manager status]", fallback)
	}
}

func TestNeedsElevationNarrowsLinuxCommands(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want bool
	}{
		{"tui", nil, true},
		{"status", []string{"status"}, false},
		{"versions", []string{"versions"}, false},
		{"logs", []string{"logs", "--tail=20"}, false},
		{"install", []string{"install"}, true},
		{"upgrade", []string{"upgrade"}, true},
		{"uninstall", []string{"uninstall"}, true},
		{"autostart", []string{"autostart", "on"}, true},
		{"start", []string{"start"}, true},
		{"stop", []string{"stop"}, true},
		{"restart", []string{"restart"}, true},
		{"reload", []string{"reload"}, true},
		{"config preview", []string{"config", "preview"}, false},
		{"config apply", []string{"config", "apply"}, true},
		{"config adopt", []string{"config", "adopt", "--force"}, false},
		{"config override edit", []string{"config", "override", "edit"}, true},
		{"config override usage", []string{"config", "override"}, false},
		{"config rules edit", []string{"config", "rules", "edit"}, true},
		{"config without subcommand", []string{"config"}, false},
		{"subscription set", []string{"subscription", "set", "https://example.com/sub"}, false},
		{"subscription update", []string{"subscription", "update"}, false},
		{"subscription sync", []string{"subscription", "sync"}, true},
		{"subscription schedule status", []string{"subscription", "schedule"}, false},
		{"subscription schedule interval", []string{"subscription", "schedule", "--interval", "1h"}, true},
		{"subscription schedule off", []string{"subscription", "schedule", "--off"}, true},
		{"legacy template", []string{"template"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := needsElevationFor("linux", tc.args); got != tc.want {
				t.Fatalf("needsElevationFor(linux, %v) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}
}

func TestNeedsElevationKeepsWindowsBehavior(t *testing.T) {
	for _, args := range [][]string{nil, {"status"}, {"config", "preview"}, {"subscription", "update"}} {
		if !needsElevationFor("windows", args) {
			t.Errorf("needsElevationFor(windows, %v) = false, want true", args)
		}
	}
	if needsElevationFor("windows", []string{"versions"}) {
		t.Error("versions must stay unprivileged on Windows")
	}
}
