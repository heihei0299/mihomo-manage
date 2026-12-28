package manager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/heihei0299/mihomo-manage/internal/configmerge"
)

func (p *configPipeline) PreviewConfig(ctx context.Context) (string, error) {
	release, err := p.acquireConfigUpdate(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	if err := p.prepareLocked(); err != nil {
		return "", err
	}
	return p.previewConfig(ctx, nil)
}

func (p *configPipeline) previewConfig(ctx context.Context, candidate *stagedSubscription) (string, error) {
	if _, err := p.subscriptionSource(); err != nil {
		return "", err
	}
	var subData []byte
	var err error
	if candidate != nil {
		subData = candidate.data
	} else {
		subData, err = p.fs.ReadFile(subscriptionDataFile)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
	}

	tmpl, tmplErr := p.fs.ReadFile(OverrideFilePath)
	if tmplErr != nil && !os.IsNotExist(tmplErr) {
		return "", tmplErr
	}

	tmplStr := ""
	if tmplErr == nil {
		tmplStr = string(tmpl)
	}

	subStr := ""
	if err == nil {
		subStr = string(subData)
	}

	if strings.Contains(tmplStr, "{{subscription}}") || strings.Contains(tmplStr, "{{routing_rules}}") {
		p.warn("config-template.yaml uses old placeholder format. Please migrate to YAML overlay format.")
	}

	return configmerge.Merge(subStr, tmplStr)
}
func (p *configPipeline) cleanupApplyStaging(staged stagedConfig, candidate *stagedSubscription, primary error) error {
	return p.cleanupStagedSubscription(candidate, p.cleanupStagedConfig(staged, primary))
}

func (p *configPipeline) buildApplyPreview(ctx context.Context, candidate *stagedSubscription) (string, error) {
	preview, err := p.previewConfig(ctx, candidate)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(preview) == "" {
		return "", fmt.Errorf("generated config is empty")
	}
	return preview, nil
}

func (p *configPipeline) stageConfig(ctx context.Context, preview string) (stagedConfig, error) {
	staged := stagedConfig{
		dir: filepath.Join(configDir, fmt.Sprintf(".mihomo-config-staging-%d", time.Now().UnixNano())),
	}
	staged.path = filepath.Join(staged.dir, "config.yaml")
	if err := p.fs.MkdirAll(staged.dir, dirPermPrivate); err != nil {
		return stagedConfig{}, fmt.Errorf("creating config staging directory: %w", err)
	}
	if err := p.fs.WriteFile(staged.path, []byte(preview), filePermPrivateRW); err != nil {
		return stagedConfig{}, p.cleanupStagedConfig(staged, fmt.Errorf("writing staged config: %w", err))
	}
	if err := ctx.Err(); err != nil {
		return stagedConfig{}, p.cleanupStagedConfig(staged, err)
	}
	return staged, nil
}

func (p *configPipeline) cleanupStagedConfig(staged stagedConfig, primary error) error {
	if cleanupErr := p.fs.RemoveAll(staged.dir); cleanupErr != nil {
		return errors.Join(primary, fmt.Errorf("cleanup staged config: %w", cleanupErr))
	}
	return primary
}

func (p *configPipeline) commitConfig(staged stagedConfig, candidate *stagedSubscription, pending ConfigApplyStatus) (postCommitCleanupErr, applyErr error) {
	configSnapshot, err := p.snapshotFile(configYAML)
	if err != nil {
		return nil, p.cleanupApplyStaging(staged, candidate, err)
	}
	subscriptionSnapshot := fileSnapshot{}
	if candidate != nil {
		subscriptionSnapshot, err = p.snapshotFile(subscriptionDataFile)
		if err != nil {
			return nil, p.cleanupApplyStaging(staged, candidate, err)
		}
		if err := p.fs.Chmod(candidate.path, filePermPrivateRW); err != nil {
			return nil, p.cleanupApplyStaging(staged, candidate, fmt.Errorf("preparing subscription data: %w", err))
		}
	}

	transaction := configTransactionState{
		State:                  configTransactionPrepared,
		ConfigExisted:          configSnapshot.exists,
		SubscriptionStaged:     candidate != nil,
		SubscriptionExisted:    subscriptionSnapshot.exists,
		StagedConfigDir:        staged.dir,
		StagedSubscriptionPath: "",
		PendingApply:           &pending,
	}
	if candidate != nil {
		transaction.StagedSubscriptionPath = candidate.path
	}
	if configSnapshot.exists {
		transaction.ConfigBackup = fmt.Sprintf("%s.bak.%d", configYAML, time.Now().UnixNano())
		if err := p.fs.WriteFile(transaction.ConfigBackup, configSnapshot.data, filePermPrivateRW); err != nil {
			return nil, p.cleanupTransactionBeforeCommit(staged, candidate, transaction, err)
		}
	}
	if candidate != nil && subscriptionSnapshot.exists {
		transaction.SubscriptionBackup = fmt.Sprintf("%s.bak.%d", subscriptionDataFile, time.Now().UnixNano())
		if err := p.fs.WriteFile(transaction.SubscriptionBackup, subscriptionSnapshot.data, filePermPrivateRW); err != nil {
			return nil, p.cleanupTransactionBeforeCommit(staged, candidate, transaction, err)
		}
	}
	if err := p.writeConfigTransaction(transaction); err != nil {
		return nil, p.cleanupTransactionBeforeCommit(staged, candidate, transaction, err)
	}

	rollback := func(primary error) error {
		var restoreErrs []error
		if err := p.restoreTransactionFile(configYAML, transaction.ConfigBackup, transaction.ConfigExisted); err != nil {
			restoreErrs = append(restoreErrs, fmt.Errorf("restore config: %w", err))
		}
		if candidate != nil {
			if err := p.restoreTransactionFile(subscriptionDataFile, transaction.SubscriptionBackup, transaction.SubscriptionExisted); err != nil {
				restoreErrs = append(restoreErrs, fmt.Errorf("restore subscription data: %w", err))
			}
		}
		if len(restoreErrs) == 0 {
			return errors.Join(primary, p.cleanupConfigTransaction(transaction, true))
		}
		return errors.Join(primary, errors.Join(restoreErrs...), p.cleanupStagedConfig(staged, p.cleanupStagedSubscription(candidate, nil)))
	}

	if err := p.fs.Rename(staged.path, configYAML); err != nil {
		return nil, rollback(fmt.Errorf("committing generated config: %w", err))
	}
	transaction.State = configTransactionConfigCommitted
	if err := p.writeConfigTransaction(transaction); err != nil {
		return nil, rollback(fmt.Errorf("recording config commit: %w", err))
	}
	if candidate != nil {
		if err := p.fs.Rename(candidate.path, subscriptionDataFile); err != nil {
			return nil, rollback(fmt.Errorf("committing subscription data: %w", err))
		}
	}
	transaction.State = configTransactionCommitted
	if err := p.writeConfigTransaction(transaction); err != nil {
		return nil, rollback(fmt.Errorf("recording subscription commit: %w", err))
	}
	// Keep the committed journal until the runtime outcome is durable.
	return p.cleanupConfigTransaction(transaction, false), nil
}

func (p *configPipeline) cleanupTransactionBeforeCommit(staged stagedConfig, candidate *stagedSubscription, transaction configTransactionState, primary error) error {
	failure := p.cleanupApplyStaging(staged, candidate, primary)
	var cleanupErrs []error
	for _, path := range []string{transaction.SubscriptionBackup} {
		if path == "" {
			continue
		}
		if err := p.fs.RemoveAll(path); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("cleanup transaction artifact %s: %w", path, err))
		}
	}
	return errors.Join(failure, errors.Join(cleanupErrs...))
}

// UpdateConfig refreshes the subscription and applies it in one transaction.
// It backs `subscription sync` and the scheduled subscription update task.
func (p *configPipeline) UpdateConfig(ctx context.Context) error {
	release, err := p.acquireConfigUpdate(ctx)
	if err != nil {
		return err
	}
	defer release()

	if err := p.prepareLocked(); err != nil {
		return err
	}
	candidate, err := p.refreshSubscription(ctx)
	if err != nil {
		// A combined refresh-and-apply failed before reaching apply, so record
		// the attempt as an apply failure rather than leaving a stale status.
		return errors.Join(err, p.recordConfigApply(ConfigApplyFailed, "", err, nil))
	}
	if err := ctx.Err(); err != nil {
		failure := p.cleanupStagedSubscription(candidate, err)
		return errors.Join(failure, p.recordConfigApply(ConfigApplyFailed, "", failure, nil))
	}
	return p.applyLocked(ctx, candidate)
}

// FetchSubscription refreshes the stored subscription data without generating or
// applying config. A local source has nothing to fetch, so it is a no-op.
func (p *configPipeline) FetchSubscription(ctx context.Context) (bool, error) {
	release, err := p.acquireConfigUpdate(ctx)
	if err != nil {
		return false, err
	}
	defer release()

	if err := p.prepareLocked(); err != nil {
		return false, err
	}
	candidate, err := p.refreshSubscription(ctx)
	if err != nil {
		return false, err
	}
	if candidate == nil {
		return false, nil
	}
	if err := p.fs.Chmod(candidate.path, filePermPrivateRW); err != nil {
		return false, p.cleanupStagedSubscription(candidate, fmt.Errorf("preparing subscription data: %w", err))
	}
	if err := p.fs.Rename(candidate.path, subscriptionDataFile); err != nil {
		return false, p.cleanupStagedSubscription(candidate, fmt.Errorf("committing subscription data: %w", err))
	}
	return true, nil
}

// ApplyConfig renders the stored subscription data with the override file and
// applies it. It never downloads subscription data.
func (p *configPipeline) ApplyConfig(ctx context.Context) error {
	release, err := p.acquireConfigUpdate(ctx)
	if err != nil {
		return err
	}
	defer release()

	if err := p.prepareLocked(); err != nil {
		return err
	}
	source, err := p.subscriptionSource()
	if err != nil {
		return err
	}
	if source == "" {
		return ErrSubscriptionSourceNotConfigured
	}
	return p.applyLocked(ctx, nil)
}

func (p *configPipeline) applyLocked(ctx context.Context, candidate *stagedSubscription) (applyErr error) {
	preview := ""
	statusRecorded := false
	// Record the subscription data that produced this render: the freshly
	// fetched candidate when present, otherwise the stored subscription data.
	candidateData := func() []byte {
		if candidate != nil {
			return candidate.data
		}
		data, err := p.fs.ReadFile(subscriptionDataFile)
		if err != nil {
			return nil
		}
		return data
	}
	defer func() {
		if applyErr != nil && !statusRecorded {
			statusErr := p.recordConfigApply(ConfigApplyFailed, preview, applyErr, candidateData())
			statusRecorded = true
			if statusErr != nil {
				applyErr = errors.Join(applyErr, statusErr)
			}
		}
	}()

	var err error
	preview, err = p.buildApplyPreview(ctx, candidate)
	if err != nil {
		return p.cleanupStagedSubscription(candidate, err)
	}

	staged, err := p.stageConfig(ctx, preview)
	if err != nil {
		return p.cleanupStagedSubscription(candidate, err)
	}

	if err := p.validate.Validate(ctx, staged.path); err != nil {
		failure := p.cleanupApplyStaging(staged, candidate, err)
		state := ConfigValidationFailed
		if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			state = ConfigApplyFailed
		}
		statusErr := p.recordConfigApply(state, preview, failure, candidateData())
		statusRecorded = true
		if statusErr != nil {
			failure = errors.Join(failure, statusErr)
		}
		return failure
	}
	if err := ctx.Err(); err != nil {
		return p.cleanupApplyStaging(staged, candidate, err)
	}

	status := newConfigApplyStatus(ConfigPendingReload, preview, nil, candidateData())
	status.ErrorSummary = "config committed; runtime reload has not been confirmed"
	postCommitCleanupErr, applyErr := p.commitConfig(staged, candidate, status)
	if applyErr != nil {
		return applyErr
	}
	// A committed journal can recover this status even if the write fails.
	// Do not let the pre-commit failure handler mislabel committed config.
	statusRecorded = true
	if err := p.writeConfigApplyStatus(status); err != nil {
		return errors.Join(postCommitCleanupErr, err)
	}

	reloadErr := p.onReload(ctx)
	if reloadErr == nil {
		status.State = ConfigApplied
	}
	failure := errors.Join(reloadErr, postCommitCleanupErr)
	status.ErrorSummary = ""
	if failure != nil {
		status.ErrorSummary = failure.Error()
	}
	if err := p.writeConfigApplyStatus(status); err != nil {
		return errors.Join(failure, err)
	}
	if err := p.fs.RemoveAll(configApplyTransactionFile); err != nil {
		failure = errors.Join(failure, fmt.Errorf("cleanup config transaction: %w", err))
		status.ErrorSummary = failure.Error()
		return errors.Join(failure, p.writeConfigApplyStatus(status))
	}
	return failure
}
