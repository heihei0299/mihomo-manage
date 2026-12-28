package system

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/heihei0299/mihomo-manage/internal/platform"
)

func TestOSSystemFileExistsReturnsFalseForMissingPath(t *testing.T) {
	exists, err := (OS{}).FileExists(t.TempDir() + "/missing")
	if err != nil {
		t.Fatalf("FileExists returned an error for a missing path: %v", err)
	}
	if exists {
		t.Fatal("FileExists reported a missing path as existing")
	}
}

func TestOSSystemFileExistsReturnsStatError(t *testing.T) {
	exists, err := (OS{}).FileExists("\x00")
	if err == nil {
		t.Fatal("FileExists should return non-NotExist stat errors")
	}
	if exists {
		t.Fatal("FileExists should not report an invalid path as existing")
	}
}

func TestOSSystemRemoveAllReturnsIOError(t *testing.T) {
	if err := (OS{}).RemoveAll("\x00"); err == nil {
		t.Fatal("RemoveAll should return filesystem errors")
	}
}

func TestOSSystemRunCommandHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (OS{}).RunCommand(ctx, "sleep", "10"); err == nil {
		t.Fatal("RunCommand should return an error after cancellation")
	}
}

func TestOSSystemDownloadHonorsCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- (OS{}).Download(ctx, server.URL, t.TempDir()+"/artifact")
	}()
	<-started
	cancel()

	if err := <-result; err == nil {
		t.Fatal("Download should return an error after context cancellation")
	}
}

func TestExpectedChecksumFromCustomMirror(t *testing.T) {
	const expected = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1.18.0/mihomo-linux-amd64-v1.18.0.gz.sha256" {
			t.Fatalf("checksum path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(expected + "  mihomo-linux-amd64-v1.18.0.gz\n"))
	}))
	defer server.Close()

	t.Setenv("MIHOMO_RELEASE_URL", server.URL+"/{version}/{asset}")
	t.Setenv("MIHOMO_RELEASE_CHECKSUM_URL", server.URL+"/{version}/{asset}.sha256")

	got, err := (OS{}).ExpectedChecksum(context.Background(), "MetaCubeX", "mihomo", "v1.18.0", "mihomo-linux-amd64-v1.18.0.gz")
	if err != nil {
		t.Fatalf("ExpectedChecksum failed: %v", err)
	}
	if got != expected {
		t.Fatalf("checksum = %q, want %q", got, expected)
	}
}

func TestExpectedChecksumRequiresCustomMetadata(t *testing.T) {
	t.Setenv("MIHOMO_RELEASE_URL", "https://mirror.example/{version}/{asset}")
	t.Setenv("MIHOMO_RELEASE_CHECKSUM_URL", "")

	_, err := (OS{}).ExpectedChecksum(context.Background(), "MetaCubeX", "mihomo", "v1.18.0", "mihomo-linux-amd64-v1.18.0.gz")
	if err == nil || !strings.Contains(err.Error(), "MIHOMO_RELEASE_CHECKSUM_URL") {
		t.Fatalf("ExpectedChecksum error = %v, want custom metadata requirement", err)
	}
}

func TestOSSystemDownloadKeepsArtifactsPrivate(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprint(existing), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "artifact")
			if existing {
				if err := os.WriteFile(path, []byte("legacy"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("synthetic download")) }))
			defer server.Close()
			if err := (OS{}).Download(context.Background(), server.URL, path); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
				t.Fatalf("mode=%o", info.Mode().Perm())
			}
		})
	}
}

func TestOSSystemDelegatesCreatedEntriesToOwnerHandoff(t *testing.T) {
	root := t.TempDir()
	var handed []string
	fs := OS{ApplyOwner: func(path string) error {
		handed = append(handed, path)
		return nil
	}}
	dir := filepath.Join(root, "deeper")
	file := filepath.Join(dir, "config.yaml")
	if err := fs.MkdirAll(dir, platform.DirPermPrivate); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := fs.WriteFile(file, []byte("mode: rule\n"), platform.FilePermPrivateRW); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	for _, want := range []string{dir, file} {
		found := false
		for _, path := range handed {
			if path == want {
				found = true
			}
		}
		if !found {
			t.Errorf("owner handoff was not called for %s; calls: %v", want, handed)
		}
	}
}

func TestOSSystemWithoutOwnerHandoffKeepsProcessOwnership(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := (OS{}).WriteFile(file, []byte("mode: rule\n"), platform.FilePermPrivateRW); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("stat created file: %v", err)
	}
}

func TestOSSystemWriteFileTightensExistingPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix mode bits")
	}
	path := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := (OS{}).WriteFile(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "new" {
		t.Fatalf("data=%q err=%v", data, err)
	}
}
