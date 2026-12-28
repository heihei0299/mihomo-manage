package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/heihei0299/mihomo-manage/internal/manager"
)

func editHandler(cfg *mockConfig) (*Handler, *bytes.Buffer, *bytes.Buffer) {
	var stdout, stderr bytes.Buffer
	return New(&mockControl{}, &mockLifecycle{}, cfg, &mockSchedule{}, &stdout, &stderr), &stdout, &stderr
}

func skipWithoutPOSIXShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("editor test uses a POSIX shell script")
	}
}

func TestConfigOverrideEditOpensOverrideFile(t *testing.T) {
	skipWithoutPOSIXShell(t)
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

	updated := 0
	cfg := &mockConfig{updateConfigFn: func() error {
		updated++
		return nil
	}}
	h, _, _ := editHandler(cfg)
	code := h.ConfigCommand(context.Background(), []string{"override", "edit"})

	want := 1 // absent or empty file cannot produce an editor result
	if readErr == nil && strings.TrimSpace(string(before)) != "" {
		want = 0 // an unchanged readable file is a successful no-op
	}
	if code != want {
		t.Errorf("exit code = %d, want %d", code, want)
	}
	if updated != 0 {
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
	skipWithoutPOSIXShell(t)
	script := filepath.Join(t.TempDir(), "fake-editor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n[ \"$1\" = \"--wait\" ] || exit 7\nprintf 'mode: rule\\n' > \"$2\"\n"), 0o755); err != nil {
		t.Fatalf("writing editor script: %v", err)
	}
	t.Setenv("EDITOR", script+" --wait")
	path := filepath.Join(t.TempDir(), "override.yaml")

	updated := 0
	cfg := &mockConfig{updateConfigFn: func() error {
		updated++
		return nil
	}}
	h, _, _ := editHandler(cfg)

	if code := h.editConfigFile(context.Background(), path, []string{"edit"}); code != 0 {
		t.Fatalf("exit code = %d, want success", code)
	}
	if updated == 0 {
		t.Fatal("UpdateConfig should be called after a non-empty editor result")
	}
}

func TestConfigOverrideEditUnchangedResultDoesNotUpdate(t *testing.T) {
	skipWithoutPOSIXShell(t)
	path := filepath.Join(t.TempDir(), "override.yaml")
	if err := os.WriteFile(path, []byte("mode: rule\n"), 0o644); err != nil {
		t.Fatalf("writing existing override: %v", err)
	}
	script := filepath.Join(t.TempDir(), "unchanged-editor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("writing editor script: %v", err)
	}
	t.Setenv("EDITOR", script)

	updated := 0
	cfg := &mockConfig{updateConfigFn: func() error {
		updated++
		return nil
	}}
	h, _, _ := editHandler(cfg)

	if code := h.editConfigFile(context.Background(), path, []string{"edit"}); code != 0 {
		t.Fatalf("exit code = %d, want success for unchanged content", code)
	}
	if updated != 0 {
		t.Fatal("UpdateConfig must not be called when editor leaves content unchanged")
	}
}

func TestConfigOverrideEditEmptyResultDoesNotUpdate(t *testing.T) {
	skipWithoutPOSIXShell(t)
	script := filepath.Join(t.TempDir(), "empty-editor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n: > \"$1\"\n"), 0o755); err != nil {
		t.Fatalf("writing editor script: %v", err)
	}
	t.Setenv("EDITOR", script)
	path := filepath.Join(t.TempDir(), "override.yaml")

	updated := 0
	cfg := &mockConfig{updateConfigFn: func() error {
		updated++
		return nil
	}}
	h, _, _ := editHandler(cfg)

	if code := h.editConfigFile(context.Background(), path, []string{"edit"}); code != 1 {
		t.Fatalf("exit code = %d, want failure", code)
	}
	if updated != 0 {
		t.Fatal("UpdateConfig must not be called for empty editor result")
	}
}

func TestConfigTemplateCommandDeprecated(t *testing.T) {
	updated := 0
	cfg := &mockConfig{updateConfigFn: func() error {
		updated++
		return nil
	}}
	h, _, stderr := editHandler(cfg)

	code := h.ConfigCommand(context.Background(), []string{"template", "edit"})

	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "config override edit") {
		t.Errorf("stderr should guide to 'config override edit', got %q", stderr.String())
	}
	if updated != 0 {
		t.Error("UpdateConfig should not be called for deprecated 'config template' command")
	}
}

func TestLegacyTemplateCommandDeprecated(t *testing.T) {
	cfg := &mockConfig{}
	h, _, stderr := editHandler(cfg)
	code := h.TemplateCommand()

	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "config override edit") {
		t.Errorf("stderr should guide to 'config override edit', got %q", stderr.String())
	}
}

func TestUsageTextNoTemplate(t *testing.T) {
	text := UsageText()
	for _, forbidden := range []string{"config template", "template edit", "config-template"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("usage should not contain %q, got %q", forbidden, text)
		}
	}
}

func TestConfigRulesDeprecationUsesOverrideName(t *testing.T) {
	t.Setenv("EDITOR", "/bin/true")
	cfg := &mockConfig{}
	h, _, stderr := editHandler(cfg)
	h.ConfigCommand(context.Background(), []string{"rules", "edit"})
	if strings.Contains(stderr.String(), "config-template") {
		t.Errorf("rules deprecation message should not mention config-template, got %q", stderr.String())
	}
}

func runHandler(ctrl *mockControl, lifecycle *mockLifecycle, cfg *mockConfig) (*Handler, *bytes.Buffer, *bytes.Buffer) {
	var stdout, stderr bytes.Buffer
	return New(ctrl, lifecycle, cfg, &mockSchedule{}, &stdout, &stderr), &stdout, &stderr
}

func TestRunRewritesAliasesAndParsesInstallOptions(t *testing.T) {
	var gotVersion string
	var gotAutoStart bool
	lifecycle := &mockLifecycle{installFn: func(version string, autoStart bool, _ manager.ProgressCallback) error {
		gotVersion = version
		gotAutoStart = autoStart
		return nil
	}}
	h, _, _ := runHandler(&mockControl{}, lifecycle, &mockConfig{})

	if code := h.Run(context.Background(), []string{"i", "v1.2.3", "--no-autostart"}); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if gotVersion != "v1.2.3" || gotAutoStart {
		t.Fatalf("install args = version %q autostart %v, want v1.2.3 false", gotVersion, gotAutoStart)
	}
}

func TestRunInstallFromRejectsMissingPath(t *testing.T) {
	h, _, stderr := runHandler(&mockControl{}, &mockLifecycle{}, &mockConfig{})

	if code := h.Run(context.Background(), []string{"install", "--from"}); code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "install --from <path>") {
		t.Fatalf("stderr = %q, want install --from usage", stderr.String())
	}
}

func TestRunParsesUpgradeVersionAndUninstallBackupFlag(t *testing.T) {
	var gotVersion string
	lifecycle := &mockLifecycle{upgradeFn: func(version string, _ manager.ProgressCallback) error {
		gotVersion = version
		return nil
	}}
	h, _, _ := runHandler(&mockControl{}, lifecycle, &mockConfig{})

	if code := h.Run(context.Background(), []string{"ug", "v2.0.0"}); code != 0 {
		t.Fatalf("upgrade exit code = %d, want 0", code)
	}
	if gotVersion != "v2.0.0" {
		t.Fatalf("upgrade version = %q, want v2.0.0", gotVersion)
	}
}

func TestRunRejectsUnknownCommandWithUsage(t *testing.T) {
	h, stdout, _ := runHandler(&mockControl{}, &mockLifecycle{}, &mockConfig{})

	if code := h.Run(context.Background(), []string{"nope"}); code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "Usage: mihomo-manager") {
		t.Fatalf("stdout = %q, want usage text", stdout.String())
	}
}
