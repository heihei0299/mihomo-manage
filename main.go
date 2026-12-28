package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/heihei0299/mihomo-manage/internal/cli"
	"github.com/heihei0299/mihomo-manage/internal/elevation"
	"github.com/heihei0299/mihomo-manage/internal/manager"
	"github.com/heihei0299/mihomo-manage/internal/ownership"
	"github.com/heihei0299/mihomo-manage/internal/platform"
	"github.com/heihei0299/mihomo-manage/internal/service"
	"github.com/heihei0299/mihomo-manage/internal/system"
	"github.com/heihei0299/mihomo-manage/internal/tui"
)

var version = "dev"

func main() {
	parsed, err := cli.ParseArguments(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if parsed.Version {
		fmt.Printf("mihomo-manager %s\n", version)
		return
	}
	if parsed.Help {
		cli.PrintUsage(os.Stdout)
		return
	}
	if !platform.IsSupported(runtime.GOOS) {
		fmt.Fprintf(os.Stderr, "unsupported platform: %s; supported platforms are %s\n", runtime.GOOS, strings.Join(platform.SupportedGOOS(), ", "))
		os.Exit(1)
	}
	oss := &system.OS{ApplyOwner: ownership.Apply}
	ownership.Prepare(os.Stderr, ownership.Dependencies{
		OwnerRecordPath:     manager.OwnerRecordPath(),
		RecordFS:            oss,
		EnsureOperationLock: func() error { return manager.EnsureInstanceOperationLock(ownership.Apply) },
		UserOwnedPaths:      manager.UserOwnedPaths,
		PruneStaleStaging:   func() error { return manager.PruneStaleConfigStaging(oss) },
	})
	if len(parsed.Command) == 1 && parsed.Command[0] == "service-run" {
		if err := service.RunWindowsService(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	svcMgr := manager.NewOSServiceManager(oss)
	sched := manager.NewNativeScheduleManager(oss, oss)
	lifecycle := manager.NewLifecycleManager(oss, oss, oss, svcMgr, sched, manager.NewFileInstanceOperationLock(ownership.Apply))
	cfg := manager.NewConfigManager(oss, oss, manager.NewConfigValidator(oss), func(ctx context.Context) error {
		return svcMgr.Reload(ctx, manager.ServiceName)
	}, manager.WithConfigUpdateLock(manager.NewFileConfigUpdateLock(ownership.Apply)), manager.WithConfigWarning(configWarningSink(len(parsed.Command) == 0, os.Stderr)))
	ctrl := manager.NewServiceControl(oss, oss, svcMgr, cfg.ValidateConfig)

	stdout := io.Writer(os.Stdout)
	if parsed.Quiet {
		stdout = io.Discard
	}
	h := cli.New(ctrl, lifecycle, cfg, sched, stdout, os.Stderr)

	if len(parsed.Command) == 0 {
		if elevation.TryElevate(cli.NeedsElevationNow(nil)) {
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

	if elevation.TryElevate(cli.NeedsElevationNow(parsed.Command)) {
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	exitCode := h.Run(ctx, parsed.Command)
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
