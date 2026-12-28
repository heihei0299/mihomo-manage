package manager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

func configContentHash(content string) string {
	hash := sha256.Sum256([]byte(content))
	return hex.EncodeToString(hash[:])
}

func (p *configPipeline) writeConfigApplyStatus(status ConfigApplyStatus) error {
	data, err := json.Marshal(status)
	if err != nil {
		return fmt.Errorf("encoding config apply status: %w", err)
	}
	if err := p.fs.MkdirAll(stateDir, dirPermPrivate); err != nil {
		return fmt.Errorf("creating state directory: %w", err)
	}
	tmpPath := configApplyStatusFile + ".tmp"
	if err := p.fs.WriteFile(tmpPath, data, filePermPrivateRW); err != nil {
		return fmt.Errorf("writing config apply status: %w", err)
	}
	if err := p.fs.Rename(tmpPath, configApplyStatusFile); err != nil {
		p.fs.RemoveAll(tmpPath)
		return fmt.Errorf("committing config apply status: %w", err)
	}
	return nil
}

func (p *configPipeline) recordConfigApply(state ConfigApplyState, preview string, applyErr error, subscriptionData []byte) error {
	return p.writeConfigApplyStatus(newConfigApplyStatus(state, preview, applyErr, subscriptionData))
}

func newConfigApplyStatus(state ConfigApplyState, preview string, applyErr error, subscriptionData []byte) ConfigApplyStatus {
	status := ConfigApplyStatus{
		State:       state,
		AttemptedAt: time.Now().UTC(),
		ConfigHash:  configContentHash(preview),
	}
	if len(subscriptionData) > 0 {
		status.SubscriptionHash = configContentHash(string(subscriptionData))
	}
	if applyErr != nil {
		status.ErrorSummary = applyErr.Error()
	}
	return status
}
func (p *configPipeline) LastConfigApply(ctx context.Context) (ConfigApplyStatus, error) {
	status, err := p.lastConfigApply(ctx)
	if err != nil {
		return status, err
	}
	p.markSubscriptionStale(&status)
	return status, nil
}

// markSubscriptionStale compares the stored subscription data with the data the
// last apply rendered. A fetch-only update changes the stored data without
// touching config, which is exactly the state this flag reports.
func (p *configPipeline) markSubscriptionStale(status *ConfigApplyStatus) {
	if status.SubscriptionHash == "" {
		return
	}
	if status.State != ConfigApplied && status.State != ConfigPendingReload {
		return
	}
	data, err := p.fs.ReadFile(subscriptionDataFile)
	if err != nil {
		return
	}
	status.SubscriptionStale = configContentHash(string(data)) != status.SubscriptionHash
}

func (p *configPipeline) lastConfigApply(ctx context.Context) (ConfigApplyStatus, error) {
	if err := ctx.Err(); err != nil {
		return ConfigApplyStatus{State: ConfigUnknown}, err
	}
	status, err := p.readConfigApplyStatus()
	if err != nil {
		return status, err
	}
	data, err := p.fs.ReadFile(configApplyTransactionFile)
	if os.IsNotExist(err) {
		return status, nil
	}
	if err != nil {
		return ConfigApplyStatus{State: ConfigUnknown}, err
	}
	var transaction configTransactionState
	if err := json.Unmarshal(data, &transaction); err != nil {
		return ConfigApplyStatus{State: ConfigUnknown}, fmt.Errorf("decoding config transaction: %w", err)
	}
	if transaction.State != configTransactionCommitted {
		return status, nil
	}
	pending, err := p.pendingTransactionApply(transaction)
	if err != nil {
		return ConfigApplyStatus{State: ConfigUnknown}, err
	}
	if sameConfigApplyAttempt(status, pending) {
		return status, nil
	}
	return pending, nil
}

func (p *configPipeline) readConfigApplyStatus() (ConfigApplyStatus, error) {
	data, err := p.fs.ReadFile(configApplyStatusFile)
	if os.IsNotExist(err) {
		return ConfigApplyStatus{State: ConfigUnknown}, nil
	}
	if err != nil {
		return ConfigApplyStatus{State: ConfigUnknown, ErrorSummary: err.Error()}, err
	}
	var status ConfigApplyStatus
	if err := json.Unmarshal(data, &status); err != nil {
		return ConfigApplyStatus{State: ConfigUnknown, ErrorSummary: fmt.Sprintf("invalid status file: %v", err)}, nil
	}
	switch status.State {
	case ConfigApplied, ConfigPendingReload, ConfigValidationFailed, ConfigApplyFailed:
		return status, nil
	default:
		return ConfigApplyStatus{State: ConfigUnknown, ErrorSummary: "unknown config apply state"}, nil
	}
}

func sameConfigApplyAttempt(status, pending ConfigApplyStatus) bool {
	return (status.State == ConfigApplied || status.State == ConfigPendingReload) &&
		status.AttemptedAt.Equal(pending.AttemptedAt) &&
		status.ConfigHash == pending.ConfigHash && status.SubscriptionHash == pending.SubscriptionHash
}

func (p *configPipeline) pendingTransactionApply(transaction configTransactionState) (ConfigApplyStatus, error) {
	if transaction.PendingApply != nil {
		pending := *transaction.PendingApply
		if pending.State != ConfigPendingReload || pending.ConfigHash == "" || pending.AttemptedAt.IsZero() {
			return ConfigApplyStatus{}, fmt.Errorf("invalid pending apply in config transaction")
		}
		return pending, nil
	}
	// Old committed journals did not identify their apply attempt. Report the
	// current disk config conservatively instead of trusting an earlier status.
	config, err := p.fs.ReadFile(configYAML)
	if err != nil {
		return ConfigApplyStatus{}, fmt.Errorf("reading committed config: %w", err)
	}
	status := newConfigApplyStatus(ConfigPendingReload, string(config), nil, nil)
	status.ErrorSummary = "config committed; runtime reload has not been confirmed"
	return status, nil
}
