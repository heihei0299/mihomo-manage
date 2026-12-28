package cli

import "runtime"

// NeedsElevation reports whether args must re-execute itself through sudo on
// the given platform. Linux elevates only what changes system state:
// installing, registering units, and controlling the service. Commands that
// merely read or rewrite the managed trees run as the invoking user, which is
// also what keeps created files theirs. Windows elevates everything except
// versions because its state lives under ProgramData.
func NeedsElevation(goos string, args []string) bool {
	if len(args) > 0 && (args[0] == "versions" || args[0] == "v") {
		return false
	}
	if goos != "linux" {
		return true
	}
	if len(args) == 0 {
		return true // TUI can install, upgrade, and control the service.
	}
	switch args[0] {
	case "status", "logs", "template", "rules":
		return false
	case "config":
		return configNeedsElevation(args[1:])
	case "subscription":
		return subscriptionNeedsElevation(args[1:])
	default:
		return true
	}
}

func configNeedsElevation(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "apply":
		return true
	case "override", "rules":
		// Editing runs $EDITOR and then applies the result, which reloads the service.
		return len(args) > 1 && args[1] == "edit"
	default:
		return false
	}
}

func subscriptionNeedsElevation(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "sync":
		return true
	case "schedule":
		// Status is read-only; --off and --interval write systemd units.
		if len(args) == 1 {
			return false
		}
		if args[1] == "--off" {
			return true
		}
		return args[1] == "--interval" && len(args) > 2
	default:
		return false
	}
}

// NeedsElevationNow answers NeedsElevation for the running platform.
func NeedsElevationNow(args []string) bool {
	return NeedsElevation(runtime.GOOS, args)
}
