package manager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

func looksLikeURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func (p *configPipeline) SetSubscriptionSource(ctx context.Context, source string) error {
	release, err := p.acquireConfigUpdate(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err := p.prepareLocked(); err != nil {
		return err
	}

	if err := p.fs.MkdirAll(stateDir, dirPermPrivate); err != nil {
		return fmt.Errorf("creating state directory: %w", err)
	}

	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return fmt.Errorf("subscription source cannot be empty")
	}

	snapshots := make(map[string]fileSnapshot, 3)
	for _, path := range []string{subscriptionDataFile, subscriptionURLFile, subscriptionSourceFile} {
		snapshot, err := p.snapshotFile(path)
		if err != nil {
			return fmt.Errorf("reading subscription state: %w", err)
		}
		snapshots[path] = snapshot
	}

	rollback := func(err error) error {
		if restoreErr := p.restoreSubscriptionState(snapshots); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return err
	}

	if looksLikeURL(trimmed) {
		if err := p.fs.WriteFile(subscriptionURLFile, []byte(trimmed), filePermPrivateRW); err != nil {
			return rollback(err)
		}
		if err := p.fs.RemoveAll(subscriptionDataFile); err != nil {
			return rollback(fmt.Errorf("removing local subscription data: %w", err))
		}
		if err := p.fs.WriteFile(subscriptionSourceFile, []byte(remoteSubscriptionSource+"\n"), filePermPrivateRW); err != nil {
			return rollback(fmt.Errorf("recording subscription source: %w", err))
		}
		return nil
	}

	if err := p.fs.WriteFile(subscriptionDataFile, []byte(source), filePermPrivateRW); err != nil {
		return rollback(err)
	}
	if err := p.fs.RemoveAll(subscriptionURLFile); err != nil {
		return rollback(fmt.Errorf("removing remote subscription URL: %w", err))
	}
	if err := p.fs.WriteFile(subscriptionSourceFile, []byte(localSubscriptionSource+"\n"), filePermPrivateRW); err != nil {
		return rollback(fmt.Errorf("recording subscription source: %w", err))
	}
	return nil
}

const (
	remoteSubscriptionSource = "remote"
	localSubscriptionSource  = "local"
)

func (p *configPipeline) filePresent(path string) (bool, error) {
	exists, err := p.fs.FileExists(path)
	if err != nil || exists {
		return exists, err
	}
	_, err = p.fs.ReadFile(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func (p *configPipeline) requireSourceValue(path, missingMessage, emptyMessage string) error {
	data, err := p.fs.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %w", missingMessage, err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return fmt.Errorf("%s", emptyMessage)
	}
	return nil
}

func (p *configPipeline) subscriptionSource() (string, error) {
	marker, err := p.fs.ReadFile(subscriptionSourceFile)
	if err == nil {
		source := strings.TrimSpace(string(marker))
		switch source {
		case remoteSubscriptionSource:
			present, err := p.filePresent(subscriptionURLFile)
			if err != nil {
				return "", fmt.Errorf("checking remote subscription URL: %w", err)
			}
			if !present {
				return "", fmt.Errorf("remote subscription source is configured but its URL is missing")
			}
			if err := p.requireSourceValue(subscriptionURLFile, "reading remote subscription URL", "remote subscription URL is empty"); err != nil {
				return "", err
			}
		case localSubscriptionSource:
			present, err := p.filePresent(subscriptionDataFile)
			if err != nil {
				return "", fmt.Errorf("checking local subscription data: %w", err)
			}
			if !present {
				return "", fmt.Errorf("local subscription source is configured but its data is missing")
			}
			if err := p.requireSourceValue(subscriptionDataFile, "reading local subscription data", "local subscription data is empty"); err != nil {
				return "", err
			}
		default:
			return "", fmt.Errorf("invalid subscription source %q", source)
		}
		return source, nil
	}
	if !os.IsNotExist(err) {
		return "", fmt.Errorf("reading subscription source: %w", err)
	}

	hasRemote, err := p.filePresent(subscriptionURLFile)
	if err != nil {
		return "", fmt.Errorf("checking legacy remote subscription URL: %w", err)
	}
	hasLocal, err := p.filePresent(subscriptionDataFile)
	if err != nil {
		return "", fmt.Errorf("checking legacy local subscription data: %w", err)
	}
	switch {
	case hasRemote && hasLocal:
		return "", fmt.Errorf("conflicting legacy subscription sources; choose remote or local explicitly")
	case hasRemote:
		if err := p.requireSourceValue(subscriptionURLFile, "reading legacy remote subscription URL", "legacy remote subscription URL is empty"); err != nil {
			return "", err
		}
		if err := p.fs.WriteFile(subscriptionSourceFile, []byte(remoteSubscriptionSource+"\n"), filePermPrivateRW); err != nil {
			return "", fmt.Errorf("migrating remote subscription source: %w", err)
		}
		return remoteSubscriptionSource, nil
	case hasLocal:
		if err := p.requireSourceValue(subscriptionDataFile, "reading legacy local subscription data", "legacy local subscription data is empty"); err != nil {
			return "", err
		}
		if err := p.fs.WriteFile(subscriptionSourceFile, []byte(localSubscriptionSource+"\n"), filePermPrivateRW); err != nil {
			return "", fmt.Errorf("migrating local subscription source: %w", err)
		}
		return localSubscriptionSource, nil
	default:
		return "", nil
	}
}

type stagedConfig struct {
	dir  string
	path string
}

type stagedSubscription struct {
	path string
	data []byte
}

func (p *configPipeline) refreshSubscription(ctx context.Context) (*stagedSubscription, error) {
	source, err := p.subscriptionSource()
	if err != nil {
		return nil, err
	}
	if source == "" {
		return nil, ErrSubscriptionSourceNotConfigured
	}
	if source != remoteSubscriptionSource {
		return nil, nil
	}

	data, err := p.fs.ReadFile(subscriptionURLFile)
	if err != nil {
		return nil, fmt.Errorf("reading subscription URL: %w", err)
	}
	url := strings.TrimSpace(string(data))
	if url == "" {
		return nil, nil
	}

	tmpPath := subscriptionDataFile + ".tmp"
	cleanupDownload := func(primary error) error {
		return errors.Join(primary, p.fs.RemoveAll(tmpPath))
	}
	if err := p.source.Download(ctx, url, tmpPath); err != nil {
		return nil, cleanupDownload(fmt.Errorf("fetching subscription: %w", err))
	}
	fetched, err := p.fs.ReadFile(tmpPath)
	if err != nil {
		return nil, cleanupDownload(err)
	}
	if len(bytes.TrimSpace(fetched)) == 0 {
		return nil, cleanupDownload(fmt.Errorf("fetched subscription content is empty"))
	}
	return &stagedSubscription{path: tmpPath, data: fetched}, nil
}

func (p *configPipeline) cleanupStagedSubscription(candidate *stagedSubscription, primary error) error {
	if candidate == nil {
		return primary
	}
	if cleanupErr := p.fs.RemoveAll(candidate.path); cleanupErr != nil {
		return errors.Join(primary, fmt.Errorf("cleanup subscription staging: %w", cleanupErr))
	}
	return primary
}
