package service

import (
	"context"
	"fmt"
	"strings"
)

type linuxSystemctl struct{ cmd CommandRunner }

func (l linuxSystemctl) isActive(ctx context.Context, name string) (bool, error) {
	out, err := l.cmd.RunCommandIgnoreExit(ctx, "systemctl", "is-active", name)
	if err != nil {
		return false, fmt.Errorf("systemctl is-active: %w", err)
	}
	return strings.TrimSpace(out) == "active", nil
}

func (l linuxSystemctl) enable(ctx context.Context, name, _ string) error {
	if _, err := l.cmd.RunCommand(ctx, "systemctl", "daemon-reload"); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %w", err)
	}
	return nil
}

func (l linuxSystemctl) disable(ctx context.Context, name string) error {
	if _, err := l.cmd.RunCommand(ctx, "systemctl", "disable", name); err != nil {
		return fmt.Errorf("systemctl disable %s: %w", name, err)
	}
	return nil
}

func (l linuxSystemctl) start(ctx context.Context, name string) error {
	if _, err := l.cmd.RunCommand(ctx, "systemctl", "start", name); err != nil {
		return fmt.Errorf("systemctl start %s: %w", name, err)
	}
	return nil
}

func (l linuxSystemctl) stop(ctx context.Context, name string) error {
	if _, err := l.cmd.RunCommand(ctx, "systemctl", "stop", name); err != nil {
		return fmt.Errorf("systemctl stop %s: %w", name, err)
	}
	return nil
}

func (l linuxSystemctl) restart(ctx context.Context, name string) error {
	if _, err := l.cmd.RunCommand(ctx, "systemctl", "restart", name); err != nil {
		return fmt.Errorf("systemctl restart %s: %w", name, err)
	}
	return nil
}

func (l linuxSystemctl) reload(ctx context.Context, name string) error {
	if _, err := l.cmd.RunCommand(ctx, "systemctl", "reload", name); err != nil {
		return fmt.Errorf("systemctl reload %s: %w", name, err)
	}
	return nil
}

func (l linuxSystemctl) isEnabled(ctx context.Context, name string) (bool, error) {
	out, err := l.cmd.RunCommandIgnoreExit(ctx, "systemctl", "is-enabled", name)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) == "enabled", nil
}

func (l linuxSystemctl) enableAutoStart(ctx context.Context, name, _ string) error {
	if _, err := l.cmd.RunCommand(ctx, "systemctl", "enable", name); err != nil {
		return fmt.Errorf("systemctl enable %s: %w", name, err)
	}
	return nil
}

func (l linuxSystemctl) disableAutoStart(ctx context.Context, name string) error {
	if _, err := l.cmd.RunCommand(ctx, "systemctl", "disable", name); err != nil {
		return fmt.Errorf("systemctl disable %s: %w", name, err)
	}
	return nil
}
