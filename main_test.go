//go:build linux

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestTUIConfigWarningsDoNotWriteToStderr(t *testing.T) {
	var stderr bytes.Buffer
	configWarningSink(true, &stderr)("migration warning")
	if stderr.Len() != 0 {
		t.Fatalf("TUI warning sink wrote to stderr: %q", stderr.String())
	}

	configWarningSink(false, &stderr)("migration warning")
	if !strings.Contains(stderr.String(), "warning: migration warning") {
		t.Fatalf("CLI warning sink output = %q, want warning", stderr.String())
	}
}

func TestHelpAndVersionExitBeforeRuntimeSetup(t *testing.T) {
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()

	for _, arg := range []string{"--help", "--version"} {
		t.Run(arg, func(t *testing.T) {
			os.Args = []string{"mihomo-manager", arg}
			main()
		})
	}
}
