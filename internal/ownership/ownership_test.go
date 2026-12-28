package ownership

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestInvokerIdentity(t *testing.T) {
	cases := []struct {
		name    string
		euid    int
		sudoUID string
		sudoGID string
		wantOK  bool
		wantUID int
		wantGID int
	}{
		{"unprivileged process", 1000, "1000", "1000", false, 0, 0},
		{"root via sudo", 0, "1000", "1000", true, 1000, 1000},
		{"root without sudo", 0, "", "", false, 0, 0},
		{"root invoking root", 0, "0", "0", false, 0, 0},
		{"missing gid", 0, "1000", "", false, 0, 0},
		{"malformed uid", 0, "shial", "1000", false, 0, 0},
		{"negative gid", 0, "1000", "-1", false, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uid, gid, ok := invokerIdentity(tc.euid, tc.sudoUID, tc.sudoGID)
			if ok != tc.wantOK || uid != tc.wantUID || gid != tc.wantGID {
				t.Fatalf("invokerIdentity(%d, %q, %q) = (%d, %d, %v), want (%d, %d, %v)",
					tc.euid, tc.sudoUID, tc.sudoGID, uid, gid, ok, tc.wantUID, tc.wantGID, tc.wantOK)
			}
		})
	}
}

func TestChownTreeMissingRootIsNotAnError(t *testing.T) {
	root := filepath.Join(t.TempDir(), "not-installed")
	if err := chownTree(root, os.Getuid(), os.Getgid()); err != nil {
		t.Fatalf("chownTree(missing root) = %v, want nil", err)
	}
}

func TestResolveOwnerIdentity(t *testing.T) {
	record := func(uid, gid int, ok bool) func() (int, int, bool) {
		return func() (int, int, bool) { return uid, gid, ok }
	}
	cases := []struct {
		name     string
		euid     int
		sudoUID  string
		sudoGID  string
		recorded func() (int, int, bool)
		wantUID  int
		wantGID  int
		wantOK   bool
	}{
		{"unprivileged process does no handover", 1000, "1000", "1000", record(2000, 2000, true), 0, 0, false},
		{"sudo invoker wins", 0, "1000", "1000", record(2000, 2001, true), 1000, 1000, true},
		{"record covers root-initiated runs", 0, "", "", record(2000, 2001, true), 2000, 2001, true},
		{"root without a record keeps root", 0, "", "", record(0, 0, false), 0, 0, false},
		{"malformed sudo falls back to the record", 0, "shial", "", record(2000, 2001, true), 2000, 2001, true},
		{"nil record is safe", 0, "", "", nil, 0, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uid, gid, ok := resolveOwnerIdentity(tc.euid, tc.sudoUID, tc.sudoGID, tc.recorded)
			if ok != tc.wantOK || uid != tc.wantUID || gid != tc.wantGID {
				t.Fatalf("resolveOwnerIdentity(%d, %q, %q) = (%d, %d, %v), want (%d, %d, %v)",
					tc.euid, tc.sudoUID, tc.sudoGID, uid, gid, ok, tc.wantUID, tc.wantGID, tc.wantOK)
			}
		})
	}
}

type recordingRecordFS struct{ calls *[]string }

func (f recordingRecordFS) MkdirAll(string, uint32) error { return nil }

func (f recordingRecordFS) WriteFile(string, []byte, uint32) error {
	*f.calls = append(*f.calls, "save")
	return nil
}

func TestPrepareElevatedCoordinatesOwnerHandover(t *testing.T) {
	var calls []string
	deps := Dependencies{
		OwnerRecordPath: filepath.Join(t.TempDir(), "owner"),
		RecordFS:        recordingRecordFS{calls: &calls},
		EnsureOperationLock: func() error {
			calls = append(calls, "lock")
			return nil
		},
		UserOwnedPaths: func() []string {
			calls = append(calls, "paths")
			return nil
		},
		PruneStaleStaging: func() error {
			calls = append(calls, "prune")
			return nil
		},
	}
	getenv := func(key string) string {
		switch key {
		case "SUDO_UID", "SUDO_GID":
			return "1000"
		}
		return ""
	}
	var stderr bytes.Buffer
	prepare(0, getenv, &stderr, deps)
	t.Cleanup(func() {
		managedOwner = ownerIdentity{}
		chownPath = os.Lchown
	})

	want := []string{"paths", "save", "lock", "prune"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestPrepareUnprivilegedSkipsOwnerHandover(t *testing.T) {
	pruned := false
	deps := Dependencies{
		OwnerRecordPath:     filepath.Join(t.TempDir(), "owner"),
		RecordFS:            recordingRecordFS{calls: new([]string)},
		EnsureOperationLock: func() error { return nil },
		UserOwnedPaths:      func() []string { return nil },
		PruneStaleStaging:   func() error { pruned = true; return nil },
	}
	prepare(1000, func(string) string { return "" }, io.Discard, deps)
	if pruned {
		t.Fatal("unprivileged prepare must not prune or coordinate ownership handover")
	}
}

func TestApplyHandsPathsInsideManagedRootsToOwner(t *testing.T) {
	root := t.TempDir()
	setManagedOwner(4242, 4242, []string{root})
	var chowned []string
	original := chownPath
	chownPath = func(path string, uid, gid int) error {
		if uid != 4242 || gid != 4242 {
			t.Fatalf("chownPath(%s) got %d:%d, want 4242:4242", path, uid, gid)
		}
		chowned = append(chowned, path)
		return nil
	}
	t.Cleanup(func() {
		chownPath = original
		managedOwner = ownerIdentity{}
	})

	inside := filepath.Join(root, "deeper", "config.yaml")
	outside := filepath.Join(filepath.Dir(root), "system.conf")
	if err := Apply(inside); err != nil {
		t.Fatalf("Apply(inside): %v", err)
	}
	if err := Apply(outside); err != nil {
		t.Fatalf("Apply(outside): %v", err)
	}
	if len(chowned) != 1 || chowned[0] != inside {
		t.Fatalf("chowned = %v, want [%s]", chowned, inside)
	}
}

func TestApplyWithoutManagedOwnerKeepsProcessOwnership(t *testing.T) {
	managedOwner = ownerIdentity{}
	calls := 0
	original := chownPath
	chownPath = func(string, int, int) error {
		calls++
		return nil
	}
	t.Cleanup(func() { chownPath = original })

	if err := Apply(filepath.Join(t.TempDir(), "config.yaml")); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if calls != 0 {
		t.Fatalf("chownPath ran %d times without a configured owner", calls)
	}
}

func TestParseOwnerRecord(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantUID int
		wantGID int
		wantOK  bool
	}{
		{"record written by an elevated run", "1000:1000\n", 1000, 1000, true},
		{"padded fields", " 1000 : 1001 \n", 1000, 1001, true},
		{"empty record", "", 0, 0, false},
		{"missing gid", "1000", 0, 0, false},
		{"root is not a managed owner", "0:0\n", 0, 0, false},
		{"negative gid", "1000:-1\n", 0, 0, false},
		{"non numeric", "shial:shial\n", 0, 0, false},
		{"extra field", "1000:1000:1000\n", 0, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uid, gid, ok := parseOwnerRecord(tc.raw)
			if ok != tc.wantOK || uid != tc.wantUID || gid != tc.wantGID {
				t.Fatalf("parseOwnerRecord(%q) = (%d, %d, %v), want (%d, %d, %v)",
					tc.raw, uid, gid, ok, tc.wantUID, tc.wantGID, tc.wantOK)
			}
		})
	}
}
