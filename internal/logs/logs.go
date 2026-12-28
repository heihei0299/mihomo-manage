// Package logs implements the `logs` CLI command and its platform log sources.
package logs

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/heihei0299/mihomo-manage/internal/platform"
)

// Run executes the logs command for goos and returns the process exit code.
// Log output goes to stdout; failures are reported on stderr.
func Run(ctx context.Context, goos, logPath string, args []string, stdout, stderr io.Writer) int {
	if err := run(ctx, goos, logPath, args, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "logs failed: %v\n", err)
		return 1
	}
	return 0
}

func run(ctx context.Context, goos, logPath string, args []string, stdout, stderr io.Writer) error {
	if goos != "linux" && goos != "windows" {
		return platform.UnsupportedPlatformError{Feature: "logs", GOOS: goos}
	}

	follow := false
	tail := 50
	for _, arg := range args {
		if arg == "--follow" || arg == "-f" {
			follow = true
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(arg, "--tail=")); strings.HasPrefix(arg, "--tail=") && err == nil {
			tail = n
		}
	}
	if tail < 0 {
		return fmt.Errorf("log tail must be non-negative")
	}
	if goos == "windows" {
		return streamLogFile(ctx, logPath, stdout, tail, follow)
	}
	journalArgs := []string{"-u", "mihomo", "-n", fmt.Sprintf("%d", tail)}
	if follow {
		journalArgs = append(journalArgs, "--follow")
	}
	cmd := exec.CommandContext(ctx, "journalctl", journalArgs...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

func streamLogFile(ctx context.Context, path string, output io.Writer, tail int, follow bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	lines := make([]string, 0)
	for {
		line, readErr := reader.ReadString('\n')
		if line != "" && tail > 0 {
			if len(lines) == tail {
				copy(lines, lines[1:])
				lines = lines[:len(lines)-1]
			}
			lines = append(lines, line)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	for _, line := range lines {
		if _, err := io.WriteString(output, line); err != nil {
			return err
		}
	}
	if !follow {
		return nil
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			if _, writeErr := io.WriteString(output, line); writeErr != nil {
				return writeErr
			}
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
