package platform

import (
	"errors"
	"testing"
)

func TestUnsupportedPlatformErrorFormatsFeatureAndOS(t *testing.T) {
	err := error(UnsupportedPlatformError{Feature: "logs", GOOS: "plan9"})
	if err.Error() != "unsupported logs platform: plan9" {
		t.Fatalf("Error() = %q", err.Error())
	}
	var target UnsupportedPlatformError
	if !errors.As(err, &target) || target.Feature != "logs" || target.GOOS != "plan9" {
		t.Fatalf("errors.As failed: %+v", target)
	}
}
