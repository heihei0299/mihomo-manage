// Package elevation performs privileged re-execution for the current platform.
// Callers decide whether elevation is needed; this package only knows how to
// obtain it.
package elevation

// TryElevate re-executes the current command with elevated privileges when
// needed is true. It reports whether the current process was replaced.
func TryElevate(needed bool) bool {
	return elevateForPlatform(needed)
}
