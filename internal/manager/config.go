package manager

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

var legacyTemplatePath = filepath.Join(configDir, "config-template.yaml")

type ConfigValidator interface {
	Validate(ctx context.Context, configPath string) error
}

type ConfigUpdateLock = OperationLock

type configManagerOption func(*configPipelineOptions)

func WithConfigUpdateLock(lock ConfigUpdateLock) configManagerOption {
	return func(opts *configPipelineOptions) { opts.Lock = lock }
}

func WithConfigWarning(warn func(string)) configManagerOption {
	return func(opts *configPipelineOptions) { opts.Warn = warn }
}

type configValidator struct {
	cmd CommandRunner
}

func (v *configValidator) Validate(ctx context.Context, configPath string) error {
	out, err := v.cmd.RunCommand(ctx, binaryPath, "-t", "-d", configDir, "-f", configPath)
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if strings.TrimSpace(out) == "" {
		return fmt.Errorf("config validation failed: %w", err)
	}
	return fmt.Errorf("config validation failed: %w: %s", err, strings.TrimSpace(out))
}

type configPipelineOptions struct {
	OnReload  func(ctx context.Context) error
	Validator ConfigValidator
	Warn      func(msg string)
	Lock      ConfigUpdateLock
}

type configPipeline struct {
	fs       FileSystem
	source   ReleaseSource
	onReload func(ctx context.Context) error
	validate ConfigValidator
	warn     func(msg string)
	lock     ConfigUpdateLock
}

func newConfigPipeline(fs FileSystem, source ReleaseSource, opts configPipelineOptions) *configPipeline {
	p := &configPipeline{fs: fs, source: source}
	if opts.OnReload != nil {
		p.onReload = opts.OnReload
	}
	if opts.Validator != nil {
		p.validate = opts.Validator
	}
	if opts.Warn != nil {
		p.warn = opts.Warn
	} else {
		p.warn = func(string) {}
	}
	if opts.Lock == nil {
		panic("manager: config update lock is required")
	}
	p.lock = opts.Lock
	return p
}

func (p *configPipeline) acquireConfigUpdate(ctx context.Context) (func(), error) {
	release, err := p.lock.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func (p *configPipeline) prepare(ctx context.Context) error {
	release, err := p.acquireConfigUpdate(ctx)
	if err != nil {
		return err
	}
	defer release()
	return p.prepareLocked()
}

func (p *configPipeline) prepareLocked() error {
	if err := p.protectConfigStorage(); err != nil {
		return err
	}
	if err := p.recoverConfigTransactionLocked(); err != nil {
		return fmt.Errorf("recovering config transaction: %w", err)
	}
	if err := p.migrateLegacyTemplateLocked(); err != nil {
		return fmt.Errorf("migrating legacy config template: %w", err)
	}
	return nil
}

// migrateLegacyTemplateLocked renames the old config-template.yaml to the
// override file on first use. The caller must hold the config update lock.
func (p *configPipeline) migrateLegacyTemplateLocked() error {
	shouldMigrate, err := p.shouldMigrateLegacyTemplate()
	if err != nil || !shouldMigrate {
		return err
	}
	if err := p.fs.Rename(legacyTemplatePath, OverrideFilePath); err != nil {
		return fmt.Errorf("renaming %s: %w", legacyTemplatePath, err)
	}
	p.warn("migrated config-template.yaml to override.yaml. The old file name is no longer recognized.")
	return nil
}

func (p *configPipeline) shouldMigrateLegacyTemplate() (bool, error) {
	legacyExists, err := p.fs.FileExists(legacyTemplatePath)
	if err != nil || !legacyExists {
		return false, err
	}
	overrideExists, err := p.fs.FileExists(OverrideFilePath)
	return !overrideExists, err
}

// ValidateConfig runs the configured ConfigValidator against the generated config.
func (p *configPipeline) ValidateConfig(ctx context.Context) error {
	if err := p.prepare(ctx); err != nil {
		return err
	}
	return p.validate.Validate(ctx, configYAML)
}
