//go:build !windows

package platform

// ProtectPathPermissions relies on Unix mode bits, which callers apply through
// the filesystem seam; no extra platform step is needed.
func ProtectPathPermissions(string, uint32) error { return nil }
