package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/heihei0299/mihomo-manage/internal/cli"
	"github.com/heihei0299/mihomo-manage/internal/editor"
	"github.com/heihei0299/mihomo-manage/internal/manager"
	"github.com/heihei0299/mihomo-manage/internal/tui"
)

var (
	version   = "dev"
	quietMode bool
)

// supportedGOOS is the platform gate: main refuses to run anywhere else and
// every platform-specific file uses the same two values.
var supportedGOOS = []string{"linux", "windows"}

func platformSupported(goos string) bool {
	for _, supported := range supportedGOOS {
		if goos == supported {
			return true
		}
	}
	return false
}

// usageCommand is one dispatchable command and a representative argv whose
// elevation requirement mirrors the real one.
type usageCommand struct {
	display string
	argv    []string
}

// usageCommands drives the Elevation section of --help, so the documented
// root requirement is rendered from needsElevationFor instead of restated.
var usageCommands = []usageCommand{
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

func main() {
	var args []string
	showHelp := false
	showVersion := false

	raw := os.Args[1:]
	for i := 0; i < len(raw); i++ {
		a := raw[i]
		switch a {
		case "--quiet", "-q":
			quietMode = true
		case "--help", "-h":
			showHelp = true
		case "--version":
			showVersion = true
		case "-v":
			showVersion = true
		case "-s":
			if i+1 >= len(raw) {
				fmt.Fprintln(os.Stderr, "usage: mihomo-manager -s <url>")
				os.Exit(1)
			}
			i++
			args = append(args, "subscription", "set", raw[i])
		case "-u":
			args = append(args, "subscription", "update")
		case "-i":
			args = append(args, "install")
		case "-c":
			args = append(args, "config", "preview")
		case "-t":
			if i+1 < len(raw) && raw[i+1] == "--off" {
				i++
				args = append(args, "subscription", "schedule", "--off")
			} else if i+2 < len(raw) && raw[i+1] == "--interval" {
				i += 2
				args = append(args, "subscription", "schedule", "--interval", raw[i])
			} else {
				args = append(args, "subscription", "schedule")
			}
		default:
			args = append(args, a)
		}
	}

	if showVersion {
		fmt.Printf("mihomo-manager %s\n", version)
		return
	}
	if showHelp {
		printUsage()
		return
	}
	if !platformSupported(runtime.GOOS) {
		fmt.Fprintf(os.Stderr, "unsupported platform: %s; supported platforms are %s\n", runtime.GOOS, strings.Join(supportedGOOS, ", "))
		os.Exit(1)
	}
	prepareManagedOwnership()
	if len(args) == 1 && args[0] == "service-run" {
		if err := manager.RunWindowsService(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	oss := &manager.OSSystem{}
	svcMgr := manager.NewOSServiceManager(oss, oss)
	sched := manager.NewNativeScheduleManager(oss, oss)
	lifecycle := manager.NewLifecycleManager(oss, oss, oss, svcMgr, sched, manager.NewFileInstanceOperationLock())
	cfg := manager.NewConfigManager(oss, oss, manager.NewConfigValidator(oss), func(ctx context.Context) error {
		return svcMgr.Reload(ctx, manager.ServiceName)
	}, manager.WithConfigUpdateLock(manager.NewFileConfigUpdateLock()), manager.WithConfigWarning(configWarningSink(len(args) == 0, os.Stderr)))
	ctrl := manager.NewServiceControl(oss, oss, svcMgr, cfg.ValidateConfig)

	stdout := io.Writer(os.Stdout)
	if quietMode {
		stdout = io.Discard
	}
	h := cli.New(ctrl, lifecycle, cfg, sched, stdout, os.Stderr)

	if len(args) == 0 {
		if tryElevate(nil) {
			return
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err := tui.Run(ctx, ctrl, lifecycle, cfg, sched)
		if err != nil {
			log.Fatal(err)
		}
		return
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

	if tryElevate(args) {
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var exitCode int

	switch args[0] {
	case "status":
		exitCode = h.Status(ctx)
	case "install":
		ver := "latest"
		autoStart := true
		fromPath := ""
		for i := 0; i < len(args[1:]); i++ {
			a := args[1:][i]
			if a == "--no-autostart" {
				autoStart = false
			} else if a == "--from" {
				if i+1 >= len(args[1:]) {
					fmt.Fprintln(os.Stderr, "usage: mihomo-manager install --from <path>")
					os.Exit(1)
				}
				i++
				fromPath = args[1:][i]
			} else if !strings.HasPrefix(a, "-") {
				ver = a
			}
		}
		if fromPath != "" {
			exitCode = h.InstallFromLocal(ctx, fromPath, autoStart)
		} else {
			exitCode = h.Install(ctx, ver, autoStart)
		}
	case "autostart":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: mihomo-manager autostart on|off")
			os.Exit(1)
		}
		switch args[1] {
		case "on":
			exitCode = h.AutoStart(ctx, true)
		case "off":
			exitCode = h.AutoStart(ctx, false)
		default:
			fmt.Fprintf(os.Stderr, "usage: mihomo-manager autostart on|off\n")
			exitCode = 1
		}
	case "config":
		exitCode = handleConfigCommand(h, cfg, ctx, args[1:])
	case "subscription":
		exitCode = handleSubscription(h, ctx, args[1:])
	case "start":
		exitCode = h.Start(ctx)
	case "stop":
		exitCode = h.Stop(ctx)
	case "restart":
		exitCode = h.Restart(ctx)
	case "reload":
		exitCode = h.Reload(ctx)
	case "uninstall":
		keepBackup := false
		for _, a := range args[1:] {
			if a == "--keep-backup" {
				keepBackup = true
			}
		}
		exitCode = h.Uninstall(ctx, keepBackup)
	case "upgrade":
		ver := "latest"
		if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
			ver = args[1]
		}
		exitCode = h.Upgrade(ctx, ver)
	case "logs":
		exitCode = cliLogs(args[1:])
	case "versions":
		exitCode = h.Versions(ctx)
	case "template":
		exitCode = handleLegacyTemplate()
	case "rules":
		fmt.Fprintln(os.Stderr, "error: 'rules' is now a config subcommand. Use 'mihomo-manager config rules edit' instead.")
		exitCode = 1
	default:
		exitCode = 1
		printUsage()
	}

	stop()
	os.Exit(exitCode)
}

func configWarningSink(tui bool, stderr io.Writer) func(string) {
	if tui {
		// Bubble Tea owns the terminal while the TUI is running; do not bypass it.
		return func(string) {}
	}
	return func(msg string) {
		fmt.Fprintln(stderr, "warning:", msg)
	}
}

func deprecatedError(msg string) int {
	fmt.Fprintln(os.Stderr, "error: "+msg)
	return 1
}

func handleConfigCommand(h *cli.Handler, cfg manager.ConfigManager, ctx context.Context, args []string) int {
	if len(args) == 0 {
		printUsage()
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
		return cliEditFile(cfg, manager.OverrideFilePath, args[1:])
	case "template":
		return deprecatedError("'config template' is deprecated. Use 'mihomo-manager config override edit' instead.")
	case "rules":
		fmt.Fprintln(os.Stderr, "warning: 'config rules' is deprecated. Add routing rules to the 'rules:' field in override.yaml instead.")
		return cliEditFile(cfg, manager.RoutingRulesPath, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown config subcommand: %s\n", args[0])
		return 1
	}
}

func handleLegacyTemplate() int {
	return deprecatedError("'template' is deprecated. Use 'mihomo-manager config override edit' instead.")
}

func handleSubscription(h *cli.Handler, ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: mihomo-manager subscription <set|update|schedule>")
		return 1
	}

	switch args[0] {
	case "set":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: mihomo-manager subscription set <url-or-data>")
			return 1
		}
		return h.SetSubscription(ctx, strings.Join(args[1:], " "))
	case "update":
		return h.FetchSubscription(ctx)
	case "sync":
		return h.Sync(ctx)
	case "schedule":
		return handleSchedule(h, ctx, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown subscription subcommand: %s\n", args[0])
		return 1
	}
}

func handleSchedule(h *cli.Handler, ctx context.Context, args []string) int {
	if len(args) == 0 {
		return h.ScheduleStatus(ctx)
	}
	switch args[0] {
	case "--interval":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: mihomo-manager subscription schedule --interval <duration>")
			return 1
		}
		d, err := time.ParseDuration(args[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid duration: %v\n", err)
			return 1
		}
		return h.SetSchedule(ctx, d)
	case "--off":
		return h.StopSchedule(ctx)
	default:
		fmt.Fprintf(os.Stderr, "unknown schedule option: %s\n", args[0])
		return 1
	}
}

func cliLogs(args []string) int {
	return cliLogsForOS(runtime.GOOS, args)
}

func cliLogsForOS(goos string, args []string) int {
	if err := runCLILogsForOS(goos, args); err != nil {
		fmt.Fprintf(os.Stderr, "logs failed: %v\n", err)
		return 1
	}
	return 0
}

func runCLILogsForOS(goos string, args []string) error {
	if goos != "linux" && goos != "windows" {
		return manager.UnsupportedPlatformError{Feature: "logs", GOOS: goos}
	}

	follow := false
	tail := 50
	for _, a := range args {
		if a == "--follow" || a == "-f" {
			follow = true
		}
		if strings.HasPrefix(a, "--tail=") {
			n, err := strconv.Atoi(strings.TrimPrefix(a, "--tail="))
			if err == nil {
				tail = n
			}
		}
	}
	if tail < 0 {
		return fmt.Errorf("log tail must be non-negative")
	}
	if goos == "windows" {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		return streamLogFile(ctx, manager.ServiceLogPath, os.Stdout, tail, follow)
	}
	journalArgs := []string{"-u", "mihomo", "-n", fmt.Sprintf("%d", tail)}
	if follow {
		journalArgs = append(journalArgs, "--follow")
	}
	cmd := exec.Command("journalctl", journalArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func cliEditFile(cfg manager.ConfigManager, path string, args []string) int {
	if len(args) != 1 || args[0] != "edit" {
		fmt.Fprintf(os.Stderr, "usage: mihomo-manager %s edit\n", path)
		return 1
	}
	before, beforeErr := os.ReadFile(path)
	hadBefore := beforeErr == nil
	if beforeErr != nil && !os.IsNotExist(beforeErr) {
		fmt.Fprintf(os.Stderr, "editor result unavailable: %v\n", beforeErr)
		return 1
	}
	cmd, err := editor.ConfiguredCommand(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "editor failed: %v\n", err)
		return 1
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "editor failed: %v\n", err)
		return 1
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "editor result unavailable: %v\n", err)
		return 1
	}
	if strings.TrimSpace(string(data)) == "" {
		fmt.Fprintln(os.Stderr, "editor result is empty")
		return 1
	}
	// A clean editor exit without changes is a successful no-op, not an apply.
	if hadBefore && bytes.Equal(before, data) {
		if !quietMode {
			fmt.Println("config unchanged")
		}
		return 0
	}
	if err := cfg.UpdateConfig(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "config update failed: %v\n", err)
		return 1
	}
	if !quietMode {
		fmt.Println("config updated")
	}
	return 0
}

func printUsage() {
	fmt.Println(usageText())
}

// elevationUsage renders which commands re-execute through sudo on Linux. The
// answer comes from needsElevationFor, so help text cannot drift from behavior.
func elevationUsage() string {
	var root, caller []string
	for _, command := range usageCommands {
		if needsElevationFor("linux", command.argv) {
			root = append(root, command.display)
			continue
		}
		caller = append(caller, command.display)
	}
	var b strings.Builder
	b.WriteString("Elevation (Linux):\n")
	b.WriteString("  root    " + strings.Join(root, ", ") + "\n")
	b.WriteString("  caller  " + strings.Join(caller, ", ") + "\n")
	b.WriteString("  Windows elevates every command; the TUI elevates on Linux.\n")
	return b.String()
}

func usageText() string {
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

Run without arguments to start the TUI.` + "\n" + elevationUsage()
}

// needsElevation reports whether a command must re-execute itself through sudo.
// Linux elevates only what changes system state: installing, registering units,
// and controlling the service. Commands that merely read or rewrite the managed
// trees run as the invoking user, which is also what keeps created files theirs.
// Windows keeps the previous behavior because its state lives under ProgramData
// and needs an elevated token.
func needsElevation(args []string) bool {
	return needsElevationFor(runtime.GOOS, args)
}

func needsElevationFor(goos string, args []string) bool {
	if len(args) > 0 && (args[0] == "versions" || args[0] == "v") {
		return false
	}
	if goos != "linux" {
		return true
	}
	if len(args) == 0 {
		return true // TUI can install, upgrade, and control the service.
	}
	switch args[0] {
	case "status", "logs", "template", "rules":
		return false
	case "config":
		return configNeedsElevation(args[1:])
	case "subscription":
		return subscriptionNeedsElevation(args[1:])
	default:
		return true
	}
}

func configNeedsElevation(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "apply":
		return true
	case "override", "rules":
		// Editing runs $EDITOR and then applies the result, which reloads the service.
		return len(args) > 1 && args[1] == "edit"
	default:
		return false
	}
}

func subscriptionNeedsElevation(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "sync":
		return true
	case "schedule":
		// Status is read-only; --off and --interval write systemd units.
		if len(args) == 1 {
			return false
		}
		if args[1] == "--off" {
			return true
		}
		return args[1] == "--interval" && len(args) > 2
	default:
		return false
	}
}

func tryElevate(args []string) bool {
	return elevateForPlatform(args)
}
