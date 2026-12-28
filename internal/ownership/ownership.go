// Package ownership records and applies the user that receives the files the
// manager creates, including repairing trees left by earlier elevated runs.
package ownership

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RecordFileSystem is the minimal file seam the owner record needs.
type RecordFileSystem interface {
	MkdirAll(path string, perm uint32) error
	WriteFile(path string, data []byte, perm uint32) error
}

// Dependencies are the manager-side capabilities ownership coordinates. The
// owner record itself belongs to this package; callers only supply the record
// location, the file seam, and the paths/invariants to repair.
type Dependencies struct {
	OwnerRecordPath     string
	RecordFS            RecordFileSystem
	EnsureOperationLock func() error
	UserOwnedPaths      func() []string
	PruneStaleStaging   func() error
}

func (d Dependencies) requireComplete() {
	if d.OwnerRecordPath == "" || d.RecordFS == nil ||
		d.EnsureOperationLock == nil || d.UserOwnedPaths == nil || d.PruneStaleStaging == nil {
		panic("ownership: all dependencies are required")
	}
}

// Prepare arranges for every file the manager creates in its user data trees
// to belong to the person who invoked it. An elevated run also repairs what
// earlier releases left root-owned, so one sudo command is enough to hand an
// existing installation back. Warnings go to stderr.
func Prepare(stderr io.Writer, deps Dependencies) {
	deps.requireComplete()
	prepare(os.Geteuid(), os.Getenv, stderr, deps)
}

func prepare(euid int, getenv func(string) string, stderr io.Writer, deps Dependencies) {
	if euid != 0 {
		warnUnownedUserRoots(stderr, deps.UserOwnedPaths())
		return
	}
	uid, gid, ok := resolveOwnerIdentity(euid, getenv("SUDO_UID"), getenv("SUDO_GID"), func() (int, int, bool) {
		return loadOwnerRecord(deps.OwnerRecordPath)
	})
	if !ok {
		return
	}
	roots := deps.UserOwnedPaths()
	setManagedOwner(uid, gid, roots)
	if err := saveOwnerRecord(deps.OwnerRecordPath, deps.RecordFS, uid, gid); err != nil {
		fmt.Fprintf(stderr, "warning: recording managed owner: %v\n", err)
	}
	if err := deps.EnsureOperationLock(); err != nil {
		fmt.Fprintf(stderr, "warning: preparing instance lock: %v\n", err)
	}
	for _, root := range roots {
		if err := chownTree(root, uid, gid); err != nil {
			fmt.Fprintf(stderr, "warning: restoring ownership of %s: %v\n", root, err)
		}
	}
	if err := deps.PruneStaleStaging(); err != nil {
		fmt.Fprintf(stderr, "warning: pruning stale config staging: %v\n", err)
	}
}

// resolveOwnerIdentity finds the user that should own the managed data. An
// explicit sudo invoker wins; otherwise the user recorded by an earlier run
// covers root-initiated work such as the scheduled subscription update.
func resolveOwnerIdentity(euid int, sudoUID, sudoGID string, recorded func() (int, int, bool)) (int, int, bool) {
	if euid != 0 {
		return 0, 0, false
	}
	if uid, gid, ok := invokerIdentity(euid, sudoUID, sudoGID); ok {
		return uid, gid, true
	}
	if recorded != nil {
		if uid, gid, ok := recorded(); ok {
			return uid, gid, true
		}
	}
	return 0, 0, false
}

// invokerIdentity resolves the unprivileged user that sudo re-executed the
// manager for. It reports false when there is no such user to restore to.
func invokerIdentity(euid int, sudoUID, sudoGID string) (int, int, bool) {
	if euid != 0 {
		return 0, 0, false
	}
	uid, err := strconv.Atoi(sudoUID)
	if err != nil || uid <= 0 {
		return 0, 0, false
	}
	gid, err := strconv.Atoi(sudoGID)
	if err != nil || gid < 0 {
		return 0, 0, false
	}
	return uid, gid, true
}

// chownTree gives every entry below root to uid:gid without following symlinks.
// A missing root is not an error; unreadable entries do not stop the remaining
// repair.
func chownTree(root string, uid, gid int) error {
	var errs []error
	walkErr := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			if path == root && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			errs = append(errs, err)
			return nil
		}
		if chownErr := os.Lchown(path, uid, gid); chownErr != nil {
			errs = append(errs, chownErr)
		}
		return nil
	})
	if walkErr != nil {
		errs = append(errs, walkErr)
	}
	return errors.Join(errs...)
}

// loadOwnerRecord reports the user recorded by an earlier elevated run.
func loadOwnerRecord(path string) (uid, gid int, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false
	}
	return parseOwnerRecord(string(data))
}

func parseOwnerRecord(raw string) (int, int, bool) {
	fields := strings.Split(strings.TrimSpace(raw), ":")
	if len(fields) != 2 {
		return 0, 0, false
	}
	uid, err := strconv.Atoi(strings.TrimSpace(fields[0]))
	if err != nil || uid <= 0 {
		return 0, 0, false
	}
	gid, err := strconv.Atoi(strings.TrimSpace(fields[1]))
	if err != nil || gid < 0 {
		return 0, 0, false
	}
	return uid, gid, true
}

// saveOwnerRecord persists the managed owner. The record itself carries the
// recorded owner, so an unprivileged manager can read it back.
func saveOwnerRecord(path string, fs RecordFileSystem, uid, gid int) error {
	if err := fs.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating state directory: %w", err)
	}
	record := fmt.Sprintf("%d:%d\n", uid, gid)
	if err := fs.WriteFile(path, []byte(record), 0o600); err != nil {
		return fmt.Errorf("writing owner record: %w", err)
	}
	return nil
}

// ownerIdentity is the user that receives ownership of everything created
// inside UserOwnedPaths while an elevated process runs. Without this handover
// every run would leave files the invoking user cannot edit.
type ownerIdentity struct {
	uid    int
	gid    int
	roots  []string
	active bool
}

var managedOwner ownerIdentity

// chownPath is a seam so tests can assert handovers without dropping files to
// another user.
var chownPath = os.Lchown

func setManagedOwner(uid, gid int, roots []string) {
	managedOwner = ownerIdentity{uid: uid, gid: gid, roots: roots, active: true}
}

// Apply hands path to the managed user when it lies inside the user data
// trees. Adapters that create managed entries call it after creating them.
func Apply(path string) error {
	if !managedOwner.active || !managedOwner.within(path) {
		return nil
	}
	if err := chownPath(path, managedOwner.uid, managedOwner.gid); err != nil {
		return fmt.Errorf("handing %s to %d:%d: %w", path, managedOwner.uid, managedOwner.gid, err)
	}
	return nil
}

func (o ownerIdentity) within(path string) bool {
	clean := filepath.Clean(path)
	for _, root := range o.roots {
		cleanRoot := filepath.Clean(root)
		if clean == cleanRoot || strings.HasPrefix(clean, cleanRoot+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}
