package lock

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestOperationLockFileIsReadableByUnprivilegedRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instance.lock")
	release, err := NewFile(path, "", 2*time.Second, nil, nil).Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer release()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat lock: %v", err)
	}
	// Windows carries only the read-only bit, so the portable claim is that
	// every user can read the lock.
	if mode := info.Mode().Perm(); mode&0o444 != 0o444 {
		t.Errorf("lock mode = %o, want every user able to read it", mode)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatalf("reopening lock read-only: %v", err)
	}
	_ = reader.Close()
}

func TestOpenOperationLockFallsBackWhenPlatformLockIsUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write into a 0500 directory")
	}
	if runtime.GOOS == "windows" {
		t.Skip("chmod does not keep Windows from writing into a 0500 directory")
	}
	fallback := filepath.Join(t.TempDir(), "fallback", "instance.lock")
	blocked := filepath.Join(t.TempDir(), "run")
	if err := os.Mkdir(blocked, 0o500); err != nil {
		t.Fatalf("mkdir blocked: %v", err)
	}
	release, err := NewFile(filepath.Join(blocked, "instance.lock"), fallback, 2*time.Second, nil, nil).Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire = %v, want the state lock fallback", err)
	}
	defer release()
	if _, err := os.Stat(fallback); err != nil {
		t.Fatalf("fallback lock %s: %v", fallback, err)
	}
}
