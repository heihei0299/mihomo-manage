package cli

import (
	"context"
	"runtime"
	"strings"

	"github.com/heihei0299/mihomo-manage/internal/logs"
	"github.com/heihei0299/mihomo-manage/internal/manager"
)

// Run dispatches one parsed command line and returns the process exit code.
// Global flags have already been removed by the composition root; aliases are
// rewritten here so callers only deal with canonical command names.
func (h *Handler) Run(ctx context.Context, args []string) int {
	args = append([]string(nil), args...)
	if len(args) == 0 {
		PrintUsage(h.stdout)
		return 1
	}
	switch args[0] {
	case "i":
		args[0] = "install"
	case "ui":
		args[0] = "uninstall"
	case "ug":
		args[0] = "upgrade"
	case "v":
		args[0] = "versions"
	}

	switch args[0] {
	case "status":
		return h.Status(ctx)
	case "install":
		return h.installCommand(ctx, args[1:])
	case "autostart":
		return h.autostartCommand(ctx, args[1:])
	case "config":
		return h.ConfigCommand(ctx, args[1:])
	case "subscription":
		return h.SubscriptionCommand(ctx, args[1:])
	case "start":
		return h.Start(ctx)
	case "stop":
		return h.Stop(ctx)
	case "restart":
		return h.Restart(ctx)
	case "reload":
		return h.Reload(ctx)
	case "uninstall":
		return h.uninstallCommand(ctx, args[1:])
	case "upgrade":
		return h.upgradeCommand(ctx, args[1:])
	case "logs":
		return logs.Run(ctx, runtime.GOOS, manager.ServiceLogPath, args[1:], h.stdout, h.stderr)
	case "versions":
		return h.Versions(ctx)
	case "template":
		return h.TemplateCommand()
	case "rules":
		h.errorf("error: 'rules' is now a config subcommand. Use 'mihomo-manager config rules edit' instead.\n")
		return 1
	default:
		PrintUsage(h.stdout)
		return 1
	}
}

func (h *Handler) installCommand(ctx context.Context, args []string) int {
	version := "latest"
	autoStart := true
	fromPath := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--no-autostart":
			autoStart = false
		case a == "--from":
			if i+1 >= len(args) {
				h.errorf("usage: mihomo-manager install --from <path>\n")
				return 1
			}
			i++
			fromPath = args[i]
		case !strings.HasPrefix(a, "-"):
			version = a
		}
	}
	if fromPath != "" {
		return h.InstallFromLocal(ctx, fromPath, autoStart)
	}
	return h.Install(ctx, version, autoStart)
}

func (h *Handler) autostartCommand(ctx context.Context, args []string) int {
	if len(args) < 1 {
		h.errorf("usage: mihomo-manager autostart on|off\n")
		return 1
	}
	switch args[0] {
	case "on":
		return h.AutoStart(ctx, true)
	case "off":
		return h.AutoStart(ctx, false)
	default:
		h.errorf("usage: mihomo-manager autostart on|off\n")
		return 1
	}
}

func (h *Handler) uninstallCommand(ctx context.Context, args []string) int {
	keepBackup := false
	for _, a := range args {
		if a == "--keep-backup" {
			keepBackup = true
		}
	}
	return h.Uninstall(ctx, keepBackup)
}

func (h *Handler) upgradeCommand(ctx context.Context, args []string) int {
	version := "latest"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		version = args[0]
	}
	return h.Upgrade(ctx, version)
}
