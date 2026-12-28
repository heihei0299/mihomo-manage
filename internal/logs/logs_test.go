package logs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/heihei0299/mihomo-manage/internal/platform"
)

func TestLogFileTailPreservesPartialLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mihomo.log")
	if err := os.WriteFile(path, []byte("first\nsecond\npartial"), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := streamLogFile(context.Background(), path, &out, 2, false); err != nil {
		t.Fatal(err)
	}
	if out.String() != "second\npartial" {
		t.Fatalf("logs = %q", out.String())
	}
}

func TestLogFileFollowStopsOnCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mihomo.log")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := streamLogFile(ctx, path, &bytes.Buffer{}, 0, true); err != nil {
		t.Fatal(err)
	}
}

func TestRunReturnsTypedUnsupportedPlatformError(t *testing.T) {
	err := run(context.Background(), "darwin", "", nil, io.Discard, io.Discard)
	var unsupported platform.UnsupportedPlatformError
	if !errors.As(err, &unsupported) {
		t.Fatalf("error = %v, want UnsupportedPlatformError", err)
	}
	if unsupported.Feature != "logs" || unsupported.GOOS != "darwin" {
		t.Fatalf("unsupported error = %+v", unsupported)
	}
}

func TestRunReportsUnsupportedPlatformFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), "darwin", "", nil, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "logs failed: unsupported logs platform: darwin") {
		t.Fatalf("stderr = %q, want unsupported diagnostic", stderr.String())
	}
}

func TestRunRejectsNegativeTail(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), "linux", "", []string{"--tail=-1"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "log tail must be non-negative") {
		t.Fatalf("stderr = %q, want negative-tail diagnostic", stderr.String())
	}
}
