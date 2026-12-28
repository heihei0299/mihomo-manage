package platform

// SupportedGOOS returns the operating systems this manager builds and runs on.
// Platform gates use this list; the storage layout for the same platforms is
// defined in paths.go.
func SupportedGOOS() []string {
	return []string{"linux", "windows"}
}

// IsSupported reports whether goos is one of the supported platforms.
func IsSupported(goos string) bool {
	for _, supported := range SupportedGOOS() {
		if goos == supported {
			return true
		}
	}
	return false
}
