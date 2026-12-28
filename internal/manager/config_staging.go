package manager

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

const (
	configStagingPrefix = ".mihomo-config-staging-"
	// A staging directory lives for seconds. Anything this old was abandoned by
	// an interrupted apply, so removing it cannot disturb a running one.
	staleStagingAge = 24 * time.Hour
)

// PruneStaleConfigStaging removes staging directories abandoned by interrupted
// applies. The directory a pending transaction still refers to is kept, and
// nothing is pruned when that journal cannot be understood.
func PruneStaleConfigStaging(fsys FileSystem) error {
	return pruneStaleConfigStaging(fsys, configDir, configApplyTransactionFile, time.Now())
}

func pruneStaleConfigStaging(fsys FileSystem, dir, transactionPath string, now time.Time) error {
	referenced, ok := referencedStagingDir(fsys, transactionPath)
	if !ok {
		return nil
	}
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	var errs []error
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), configStagingPrefix) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if path == referenced {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if now.Sub(info.ModTime()) < staleStagingAge {
			continue
		}
		if err := fsys.RemoveAll(path); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// referencedStagingDir reports the staging directory of the pending config
// transaction. ok is false when the journal exists but cannot be understood, so
// the caller skips pruning instead of deleting a directory still in use.
func referencedStagingDir(fsys FileSystem, transactionPath string) (string, bool) {
	data, err := fsys.ReadFile(transactionPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", true
		}
		return "", false
	}
	var transaction configTransactionState
	if err := json.Unmarshal(data, &transaction); err != nil {
		return "", false
	}
	return transaction.StagedConfigDir, true
}
