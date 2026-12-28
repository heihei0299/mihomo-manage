package manager

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/heihei0299/mihomo-manage/internal/release"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

func (m *lifecycleManager) downloadAndDecompress(ctx context.Context, version string, onProgress ProgressCallback, checkPhase, fetchPhase InstallationPhase) (string, error) {
	tempPath := fmt.Sprintf("%s.tmp.%s", binaryPath, version)
	assetURL := release.URL(runtime.GOOS, runtime.GOARCH, version)
	assetName := releaseAssetName(assetURL)
	archiveExtension := path.Ext(assetName)
	if archiveExtension == "" {
		archiveExtension = ".gz"
	}
	archivePath := tempPath + archiveExtension

	onProgress(ProgressEvent{Phase: checkPhase, Message: fmt.Sprintf("Checking mihomo %s", version)})
	expected, err := m.source.ExpectedChecksum(ctx, "MetaCubeX", "mihomo", version, assetName)
	if err != nil {
		onProgress(ProgressEvent{Phase: checkPhase, Message: "Checksum unavailable", Error: err})
		return "", fmt.Errorf("checksum unavailable: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	onProgress(ProgressEvent{Phase: fetchPhase, Message: fmt.Sprintf("Downloading mihomo %s", version)})
	if err := m.source.Download(ctx, assetURL, archivePath); err != nil {
		onProgress(ProgressEvent{Phase: fetchPhase, Message: "Download failed", Error: err})
		return "", withCleanupError(fmt.Errorf("download failed: %w", err), m.fs, archivePath, tempPath)
	}
	if err := ctx.Err(); err != nil {
		return "", withCleanupError(err, m.fs, archivePath, tempPath)
	}
	if err := verifyChecksum(m.fs, archivePath, expected, assetName); err != nil {
		onProgress(ProgressEvent{Phase: checkPhase, Message: "Checksum verification failed", Error: err})
		return "", withCleanupError(err, m.fs, archivePath, tempPath)
	}
	onProgress(ProgressEvent{Phase: checkPhase, Message: "Checksum verified"})
	onProgress(ProgressEvent{Phase: fetchPhase, Message: "Decompressing"})
	if err := m.decompressRelease(archivePath, tempPath); err != nil {
		return "", withCleanupError(fmt.Errorf("decompress failed: %w", err), m.fs, archivePath, tempPath)
	}
	if err := ctx.Err(); err != nil {
		return "", withCleanupError(err, m.fs, archivePath, tempPath)
	}
	if err := m.fs.RemoveAll(archivePath); err != nil {
		return "", withCleanupError(fmt.Errorf("cleanup downloaded artifact: %w", err), m.fs, archivePath, tempPath)
	}
	onProgress(ProgressEvent{Phase: fetchPhase, Message: "Download complete"})
	return tempPath, nil
}

func releaseAssetName(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err == nil && parsed.Path != "" {
		return path.Base(parsed.Path)
	}
	return path.Base(rawURL)
}

func verifyChecksum(fs FileSystem, filePath, expected, assetName string) error {
	normalized, err := release.NormalizeChecksum(expected, assetName)
	if err != nil {
		return fmt.Errorf("invalid checksum for %s: %w", assetName, err)
	}
	data, err := fs.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("reading downloaded artifact: %w", err)
	}
	actualBytes := sha256.Sum256(data)
	actual := hex.EncodeToString(actualBytes[:])
	if !strings.EqualFold(actual, normalized) {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", assetName, actual, normalized)
	}
	return nil
}

func (m *lifecycleManager) decompressGzip(src, dest string) error {
	data, err := m.fs.ReadFile(src)
	if err != nil {
		return err
	}
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decompress: %w", err)
	}
	defer gr.Close()
	decompressed, err := io.ReadAll(gr)
	if err != nil {
		return fmt.Errorf("decompress read: %w", err)
	}
	gr.Close()
	return m.fs.WriteFile(dest, decompressed, filePermUserRWX)
}

func (m *lifecycleManager) decompressRelease(src, dest string) error {
	if strings.EqualFold(filepath.Ext(src), ".zip") {
		data, err := m.fs.ReadFile(src)
		if err != nil {
			return err
		}
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return fmt.Errorf("reading ZIP archive: %w", err)
		}
		var executable *zip.File
		for _, file := range archive.File {
			if file.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(file.Name), ".exe") {
				continue
			}
			if executable != nil {
				return errors.New("ZIP archive contains multiple executables")
			}
			executable = file
		}
		if executable == nil {
			return errors.New("ZIP archive contains no executable")
		}
		reader, err := executable.Open()
		if err != nil {
			return err
		}
		defer reader.Close()
		content, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		return m.fs.WriteFile(dest, content, filePermUserRWX)
	}
	return m.decompressGzip(src, dest)
}
