package manager

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

const (
	configTransactionPrepared        = "prepared"
	configTransactionConfigCommitted = "config-committed"
	configTransactionCommitted       = "committed"
)

type configTransactionState struct {
	State                  string             `json:"state"`
	ConfigBackup           string             `json:"config_backup,omitempty"`
	ConfigExisted          bool               `json:"config_existed"`
	SubscriptionBackup     string             `json:"subscription_backup,omitempty"`
	SubscriptionStaged     bool               `json:"subscription_staged"`
	SubscriptionExisted    bool               `json:"subscription_existed"`
	StagedConfigDir        string             `json:"staged_config_dir,omitempty"`
	StagedSubscriptionPath string             `json:"staged_subscription_path,omitempty"`
	PendingApply           *ConfigApplyStatus `json:"pending_apply,omitempty"`
}

func (p *configPipeline) writeConfigTransaction(transaction configTransactionState) error {
	data, err := json.Marshal(transaction)
	if err != nil {
		return fmt.Errorf("encoding config transaction: %w", err)
	}
	if err := p.fs.MkdirAll(stateDir, dirPermPrivate); err != nil {
		return fmt.Errorf("creating state directory: %w", err)
	}
	tmpPath := configApplyTransactionFile + ".tmp"
	if err := p.fs.WriteFile(tmpPath, data, filePermPrivateRW); err != nil {
		return fmt.Errorf("writing config transaction: %w", err)
	}
	if err := p.fs.Rename(tmpPath, configApplyTransactionFile); err != nil {
		return errors.Join(fmt.Errorf("committing config transaction: %w", err), p.fs.RemoveAll(tmpPath))
	}
	return nil
}

func (p *configPipeline) restoreTransactionFile(path, backup string, existed bool) error {
	if !existed {
		return p.fs.RemoveAll(path)
	}
	data, err := p.fs.ReadFile(backup)
	if err != nil {
		return fmt.Errorf("reading backup %s: %w", backup, err)
	}
	return p.fs.WriteFile(path, data, filePermPrivateRW)
}

func (p *configPipeline) cleanupConfigTransaction(transaction configTransactionState, removeMarker bool) error {
	// config backups are durable recovery artifacts kept for the existing
	// rollback/manual-recovery contract; subscription backups are transaction-local.
	paths := []string{
		transaction.StagedConfigDir,
		transaction.StagedSubscriptionPath,
		transaction.SubscriptionBackup,
	}
	if removeMarker {
		paths = append(paths, configApplyTransactionFile)
	}
	var cleanupErrs []error
	for _, path := range paths {
		if path == "" {
			continue
		}
		if err := p.fs.RemoveAll(path); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("cleanup transaction artifact %s: %w", path, err))
		}
	}
	return errors.Join(cleanupErrs...)
}

func (p *configPipeline) recoverConfigTransactionLocked() error {
	data, err := p.fs.ReadFile(configApplyTransactionFile)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading config transaction: %w", err)
	}
	var transaction configTransactionState
	if err := json.Unmarshal(data, &transaction); err != nil {
		return fmt.Errorf("decoding config transaction: %w", err)
	}
	if transaction.State == configTransactionCommitted {
		pending, err := p.pendingTransactionApply(transaction)
		if err != nil {
			return err
		}
		status, err := p.readConfigApplyStatus()
		if err != nil {
			return err
		}
		if !sameConfigApplyAttempt(status, pending) {
			if err := p.writeConfigApplyStatus(pending); err != nil {
				return err
			}
		}
		return p.cleanupConfigTransaction(transaction, true)
	}
	if transaction.State != configTransactionPrepared && transaction.State != configTransactionConfigCommitted {
		return fmt.Errorf("unknown config transaction state %q", transaction.State)
	}
	var restoreErrs []error
	if err := p.restoreTransactionFile(configYAML, transaction.ConfigBackup, transaction.ConfigExisted); err != nil {
		restoreErrs = append(restoreErrs, fmt.Errorf("restore config: %w", err))
	}
	if transaction.SubscriptionStaged {
		if err := p.restoreTransactionFile(subscriptionDataFile, transaction.SubscriptionBackup, transaction.SubscriptionExisted); err != nil {
			restoreErrs = append(restoreErrs, fmt.Errorf("restore subscription data: %w", err))
		}
	}
	if len(restoreErrs) > 0 {
		return errors.Join(restoreErrs...)
	}
	return p.cleanupConfigTransaction(transaction, true)
}

type fileSnapshot struct {
	data   []byte
	exists bool
}

func (p *configPipeline) snapshotFile(path string) (fileSnapshot, error) {
	data, err := p.fs.ReadFile(path)
	if err == nil {
		return fileSnapshot{data: data, exists: true}, nil
	}
	if os.IsNotExist(err) {
		return fileSnapshot{}, nil
	}
	return fileSnapshot{}, err
}

func (p *configPipeline) restoreFile(path string, snapshot fileSnapshot) error {
	if snapshot.exists {
		return p.fs.WriteFile(path, snapshot.data, filePermPrivateRW)
	}
	return p.fs.RemoveAll(path)
}

func (p *configPipeline) restoreSubscriptionState(snapshots map[string]fileSnapshot) error {
	var restoreErrs []error
	for _, path := range []string{subscriptionDataFile, subscriptionURLFile, subscriptionSourceFile} {
		if err := p.restoreFile(path, snapshots[path]); err != nil {
			restoreErrs = append(restoreErrs, fmt.Errorf("restore %s: %w", path, err))
		}
	}
	return errors.Join(restoreErrs...)
}
