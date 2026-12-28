package manager

import (
	"context"
	"io/fs"
)

type FileSystem interface {
	FileExists(path string) (bool, error)
	ReadFile(path string) ([]byte, error)
	WriteFile(path string, data []byte, perm uint32) error
	RemoveAll(path string) error
	Rename(oldPath, newPath string) error
	MkdirAll(path string, perm uint32) error
	Chmod(path string, perm uint32) error
	ReadDir(path string) ([]fs.DirEntry, error)
}

type CommandRunner interface {
	RunCommand(ctx context.Context, name string, args ...string) (string, error)
	RunCommandIgnoreExit(ctx context.Context, name string, args ...string) (string, error)
}
