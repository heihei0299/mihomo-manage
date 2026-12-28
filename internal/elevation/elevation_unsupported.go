//go:build !linux && !windows

package elevation

func elevateForPlatform(bool) bool { return false }
