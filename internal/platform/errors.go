// Package platform holds OS support, storage layout, permission, and error
// contracts shared by platform-dependent adapters that must not import the
// manager domain.
package platform

import "fmt"

// UnsupportedPlatformError is returned when an operation has no implementation
// for the current operating system. Callers can use errors.As when they need to
// distinguish unsupported-platform behavior from an operational failure.
type UnsupportedPlatformError struct {
	Feature string
	GOOS    string
}

func (e UnsupportedPlatformError) Error() string {
	return fmt.Sprintf("unsupported %s platform: %s", e.Feature, e.GOOS)
}
