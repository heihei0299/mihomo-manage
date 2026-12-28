//go:build !linux

package ownership

import "io"

// warnUnownedUserRoots is Linux-only: other platforms use ACLs instead of
// numeric ownership.
func warnUnownedUserRoots(io.Writer, []string) {}
