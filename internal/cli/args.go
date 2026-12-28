package cli

import "errors"

// Arguments is the result of parsing the global flags that may appear before
// or among a command line. Command is the canonical argument vector handed to
// Handler.Run; global flags never reach it.
type Arguments struct {
	Command []string
	Quiet   bool
	Help    bool
	Version bool
}

// ParseArguments rewrites global flags and short aliases into the canonical
// command vector. It performs no I/O and leaves command-specific parsing to
// Handler.Run.
func ParseArguments(raw []string) (Arguments, error) {
	var parsed Arguments
	for i := 0; i < len(raw); i++ {
		a := raw[i]
		switch a {
		case "--quiet", "-q":
			parsed.Quiet = true
		case "--help", "-h":
			parsed.Help = true
		case "--version", "-v":
			parsed.Version = true
		case "-s":
			if i+1 >= len(raw) {
				return Arguments{}, errors.New("usage: mihomo-manager -s <url>")
			}
			i++
			parsed.Command = append(parsed.Command, "subscription", "set", raw[i])
		case "-u":
			parsed.Command = append(parsed.Command, "subscription", "update")
		case "-i":
			parsed.Command = append(parsed.Command, "install")
		case "-c":
			parsed.Command = append(parsed.Command, "config", "preview")
		case "-t":
			switch {
			case i+1 < len(raw) && raw[i+1] == "--off":
				i++
				parsed.Command = append(parsed.Command, "subscription", "schedule", "--off")
			case i+2 < len(raw) && raw[i+1] == "--interval":
				i += 2
				parsed.Command = append(parsed.Command, "subscription", "schedule", "--interval", raw[i])
			default:
				parsed.Command = append(parsed.Command, "subscription", "schedule")
			}
		default:
			parsed.Command = append(parsed.Command, a)
		}
	}
	return parsed, nil
}
