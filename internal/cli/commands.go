package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/heihei0299/mihomo-manage/internal/editor"
	"github.com/heihei0299/mihomo-manage/internal/manager"
)

// Command is one dispatchable command and a representative argv whose
// elevation requirement mirrors the real one.
type Command struct {
	Display string
	Argv    []string
}

// Commands drives the Elevation section of --help, so the documented root
// requirement is rendered from NeedsElevation instead of restated.
var Commands = []Command{
	{"status", []string{"status"}},
	{"start", []string{"start"}},
	{"stop", []string{"stop"}},
	{"restart", []string{"restart"}},
	{"reload", []string{"reload"}},
	{"logs", []string{"logs"}},
	{"versions", []string{"versions"}},
	{"install", []string{"install"}},
	{"upgrade", []string{"upgrade"}},
	{"uninstall", []string{"uninstall"}},
	{"autostart", []string{"autostart", "on"}},
	{"subscription set", []string{"subscription", "set", "x"}},
	{"subscription update", []string{"subscription", "update"}},
	{"subscription sync", []string{"subscription", "sync"}},
	{"subscription schedule", []string{"subscription", "schedule"}},
	{"subscription schedule --interval", []string{"subscription", "schedule", "--interval", "1h"}},
	{"subscription schedule --off", []string{"subscription", "schedule", "--off"}},
	{"config preview", []string{"config", "preview"}},
	{"config apply", []string{"config", "apply"}},
	{"config adopt", []string{"config", "adopt"}},
	{"config override edit", []string{"config", "override", "edit"}},
	{"config rules edit", []string{"config", "rules", "edit"}},
	{"(no arguments: TUI)", nil},
}

// ElevationUsage renders which commands re-execute through sudo on Linux. The
// answer comes from NeedsElevation, so help text cannot drift from behavior.
func ElevationUsage() string {
	var root, caller []string
	for _, command := range Commands {
		if NeedsElevation("linux", command.Argv) {
			root = append(root, command.Display)
			continue
		}
		caller = append(caller, command.Display)
	}
	var b strings.Builder
	b.WriteString("Elevation (Linux):\n")
	b.WriteString("  root    " + strings.Join(root, ", ") + "\n")
	b.WriteString("  caller  " + strings.Join(caller, ", ") + "\n")
	b.WriteString("  Windows elevates every command; the TUI elevates on Linux.\n")
	return b.String()
}

// UsageText is the complete --help body.
func UsageText() string {
	return `Usage: mihomo-manager [command]

Flags:
  -c              Preview generated config
  -h, --help      Show this help
  -i              Install mihomo (alias: install)
  -q, --quiet     Suppress non-error output
  -s <url>        Set subscription source
  -t [opt]        View/configure auto-refresh (--interval|--off)
  -u              Refresh subscription data (does not touch config)
  -v, --version   Show version

Basic operations:
  status                  Show mihomo status
  start                   Start mihomo
  stop                    Stop mihomo
  restart                 Restart mihomo
  reload                  Reload config
  logs [--tail=N] [--follow]  View mihomo logs

Subscription:
  subscription set <s>        Set subscription source
  subscription update         Refresh subscription data only (does not touch config)
  subscription sync           Refresh subscription data and apply it
  subscription schedule [opt] View/configure auto-refresh (--interval|--off)

Config:
  config preview              Preview generated config
  config apply                Generate and apply config from stored subscription data
  config adopt [--force]      Adopt manual config.yaml changes into override
  config override edit        Edit override file ($EDITOR)

Environments:
  MIHOMO_DOWNLOAD_PROXY=<url>   Proxy for GitHub core download (e.g. http://127.0.0.1:10809)
  MIHOMO_RELEASE_URL=<tmpl>     Download URL template with {os} {arch} {version} placeholders
  MIHOMO_RELEASE_CHECKSUM_URL=<tmpl>  Checksum URL template with {version} {asset} placeholders

Lifecycle:
  install/i [ver] [--no-autostart] [--from <path>]   Install mihomo (default: latest; --from for local .gz/.zip/binary)
  upgrade/ug [ver]                    Upgrade mihomo (default: latest)
  uninstall/ui [--keep-backup]        Remove mihomo
  autostart on|off                    Toggle auto-start on boot
  versions/v                          List available versions

Run without arguments to start the TUI.` + "\n" + ElevationUsage()
}

// PrintUsage writes the help body to w.
func PrintUsage(w io.Writer) {
	fmt.Fprintln(w, UsageText())
}

// ConfigCommand handles the `config` subcommand family.
func (h *Handler) ConfigCommand(ctx context.Context, args []string) int {
	if len(args) == 0 {
		PrintUsage(h.stdout)
		return 1
	}
	switch args[0] {
	case "preview":
		return h.PreviewConfig(ctx)
	case "apply":
		return h.ApplyConfig(ctx)
	case "adopt":
		force := false
		for _, a := range args[1:] {
			if a == "--force" {
				force = true
			}
		}
		return h.AdoptConfig(ctx, force)
	case "override":
		return h.editConfigFile(ctx, manager.OverrideFilePath, args[1:])
	case "template":
		return h.deprecatedError("'config template' is deprecated. Use 'mihomo-manager config override edit' instead.")
	case "rules":
		h.errorf("warning: 'config rules' is deprecated. Add routing rules to the 'rules:' field in override.yaml instead.\n")
		return h.editConfigFile(ctx, manager.RoutingRulesPath, args[1:])
	default:
		h.errorf("unknown config subcommand: %s\n", args[0])
		return 1
	}
}

// SubscriptionCommand handles the `subscription` subcommand family.
func (h *Handler) SubscriptionCommand(ctx context.Context, args []string) int {
	if len(args) == 0 {
		h.errorf("usage: mihomo-manager subscription <set|update|schedule>\n")
		return 1
	}

	switch args[0] {
	case "set":
		if len(args) < 2 {
			h.errorf("usage: mihomo-manager subscription set <url-or-data>\n")
			return 1
		}
		return h.SetSubscription(ctx, strings.Join(args[1:], " "))
	case "update":
		return h.FetchSubscription(ctx)
	case "sync":
		return h.Sync(ctx)
	case "schedule":
		return h.ScheduleCommand(ctx, args[1:])
	default:
		h.errorf("unknown subscription subcommand: %s\n", args[0])
		return 1
	}
}

// ScheduleCommand handles `subscription schedule` options.
func (h *Handler) ScheduleCommand(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return h.ScheduleStatus(ctx)
	}
	switch args[0] {
	case "--interval":
		if len(args) < 2 {
			h.errorf("usage: mihomo-manager subscription schedule --interval <duration>\n")
			return 1
		}
		d, err := time.ParseDuration(args[1])
		if err != nil {
			h.errorf("invalid duration: %v\n", err)
			return 1
		}
		return h.SetSchedule(ctx, d)
	case "--off":
		return h.StopSchedule(ctx)
	default:
		h.errorf("unknown schedule option: %s\n", args[0])
		return 1
	}
}

// TemplateCommand reports the removed top-level `template` command.
func (h *Handler) TemplateCommand() int {
	return h.deprecatedError("'template' is deprecated. Use 'mihomo-manager config override edit' instead.")
}

func (h *Handler) deprecatedError(msg string) int {
	h.errorf("error: %s\n", msg)
	return 1
}

func (h *Handler) editConfigFile(ctx context.Context, path string, args []string) int {
	if len(args) != 1 || args[0] != "edit" {
		h.errorf("usage: mihomo-manager %s edit\n", path)
		return 1
	}
	before, beforeErr := os.ReadFile(path)
	hadBefore := beforeErr == nil
	if beforeErr != nil && !os.IsNotExist(beforeErr) {
		h.errorf("editor result unavailable: %v\n", beforeErr)
		return 1
	}
	cmd, err := editor.ConfiguredCommand(path)
	if err != nil {
		h.errorf("editor failed: %v\n", err)
		return 1
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = h.stdout
	cmd.Stderr = h.stderr
	if err := cmd.Run(); err != nil {
		h.errorf("editor failed: %v\n", err)
		return 1
	}
	data, err := os.ReadFile(path)
	if err != nil {
		h.errorf("editor result unavailable: %v\n", err)
		return 1
	}
	if strings.TrimSpace(string(data)) == "" {
		h.errorf("editor result is empty\n")
		return 1
	}
	// A clean editor exit without changes is a successful no-op, not an apply.
	if hadBefore && bytes.Equal(before, data) {
		h.println("config unchanged")
		return 0
	}
	if err := h.config.UpdateConfig(ctx); err != nil {
		h.errorf("config update failed: %v\n", err)
		return 1
	}
	h.println("config updated")
	return 0
}
