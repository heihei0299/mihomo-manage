//go:build !windows

package service

import (
	"context"

	"github.com/heihei0299/mihomo-manage/internal/platform"
)

func newWindowsServiceStrategy() osStrategy { return nil }

func checkWindowsServiceTarget(context.Context, string) error {
	return platform.UnsupportedPlatformError{Feature: "service", GOOS: "windows"}
}

// RunWindowsService is reached only by the Windows service entry point.
func RunWindowsService() error {
	return platform.UnsupportedPlatformError{Feature: "service", GOOS: "windows"}
}
