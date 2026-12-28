package editor

import (
	"path/filepath"
	"testing"
)

func TestCommandPreservesArguments(t *testing.T) {
	cmd, err := Command("code --wait", "/tmp/subscription")
	if err != nil {
		t.Fatalf("Command failed: %v", err)
	}
	if filepath.Base(cmd.Path) != "code" {
		t.Fatalf("editor path = %q, want code", cmd.Path)
	}
	want := []string{"code", "--wait", "/tmp/subscription"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("editor args = %v, want %v", cmd.Args, want)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("editor args = %v, want %v", cmd.Args, want)
		}
	}
}
