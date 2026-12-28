package manager

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/heihei0299/mihomo-manage/internal/system"
)

func TestPruneStaleConfigStagingKeepsJournalReferenceAndFreshEntries(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, configStagingPrefix+"stale")
	fresh := filepath.Join(dir, configStagingPrefix+"fresh")
	referenced := filepath.Join(dir, configStagingPrefix+"referenced")
	for _, path := range []string{stale, fresh, referenced} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", path, err)
		}
	}
	past := time.Now().Add(-2 * staleStagingAge)
	for _, path := range []string{stale, referenced} {
		if err := os.Chtimes(path, past, past); err != nil {
			t.Fatalf("chtimes %s: %v", path, err)
		}
	}
	journal := filepath.Join(dir, "config-apply-transaction.json")
	content := "{\"state\":\"prepared\",\"staged_config_dir\":" + strconv.Quote(referenced) + "}"
	if err := os.WriteFile(journal, []byte(content), 0o600); err != nil {
		t.Fatalf("write journal: %v", err)
	}

	if err := pruneStaleConfigStaging(system.OS{}, dir, journal, time.Now()); err != nil {
		t.Fatalf("pruneStaleConfigStaging: %v", err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale staging directory survived: %v", err)
	}
	for _, path := range []string{fresh, referenced} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s was pruned: %v", path, err)
		}
	}
}

func TestPruneStaleConfigStagingKeepsEntriesWhenJournalIsUnreadable(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, configStagingPrefix+"stale")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	past := time.Now().Add(-2 * staleStagingAge)
	if err := os.Chtimes(stale, past, past); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	journal := filepath.Join(dir, "config-apply-transaction.json")
	if err := os.WriteFile(journal, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write journal: %v", err)
	}

	if err := pruneStaleConfigStaging(system.OS{}, dir, journal, time.Now()); err != nil {
		t.Fatalf("pruneStaleConfigStaging: %v", err)
	}
	if _, err := os.Stat(stale); err != nil {
		t.Errorf("staging directory was pruned while the journal was unreadable: %v", err)
	}
}

func TestPruneStaleConfigStagingIgnoresMissingConfigDir(t *testing.T) {
	dir := t.TempDir()
	err := pruneStaleConfigStaging(system.OS{}, filepath.Join(dir, "absent"), filepath.Join(dir, "journal"), time.Now())
	if err != nil {
		t.Fatalf("pruneStaleConfigStaging = %v, want nil for a missing config directory", err)
	}
}
