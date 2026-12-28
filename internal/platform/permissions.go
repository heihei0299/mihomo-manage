package platform

const (
	// FilePermUserRW is owner-writable, world-readable data.
	FilePermUserRW = 0644
	// FilePermUserRWX is owner-writable, executable data.
	FilePermUserRWX = 0755
	// FilePermPrivateRW is owner-only readable and writable data.
	FilePermPrivateRW = 0600
	// DirPermPrivate is an owner-only directory.
	DirPermPrivate = 0700
)
