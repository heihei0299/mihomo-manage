package platform

import "testing"

func TestIsSupported(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		if !IsSupported(goos) {
			t.Errorf("IsSupported(%q) = false, want true", goos)
		}
	}
	for _, goos := range []string{"darwin", "plan9", ""} {
		if IsSupported(goos) {
			t.Errorf("IsSupported(%q) = true, want false", goos)
		}
	}
}
