package cli

import (
	"reflect"
	"testing"
)

func TestParseArgumentsRewritesGlobalFlags(t *testing.T) {
	tests := []struct {
		name string
		raw  []string
		want Arguments
	}{
		{
			name: "quiet status",
			raw:  []string{"--quiet", "status"},
			want: Arguments{Command: []string{"status"}, Quiet: true},
		},
		{
			name: "help and version flags",
			raw:  []string{"-h", "--version"},
			want: Arguments{Help: true, Version: true},
		},
		{
			name: "set subscription",
			raw:  []string{"-s", "https://example.test/sub"},
			want: Arguments{Command: []string{"subscription", "set", "https://example.test/sub"}},
		},
		{
			name: "update and install aliases",
			raw:  []string{"-u", "-i", "-c"},
			want: Arguments{Command: []string{"subscription", "update", "install", "config", "preview"}},
		},
		{
			name: "schedule status",
			raw:  []string{"-t"},
			want: Arguments{Command: []string{"subscription", "schedule"}},
		},
		{
			name: "schedule off",
			raw:  []string{"-t", "--off"},
			want: Arguments{Command: []string{"subscription", "schedule", "--off"}},
		},
		{
			name: "schedule interval",
			raw:  []string{"-t", "--interval", "2h"},
			want: Arguments{Command: []string{"subscription", "schedule", "--interval", "2h"}},
		},
		{
			name: "unknown arguments pass through in order",
			raw:  []string{"config", "adopt", "--force"},
			want: Arguments{Command: []string{"config", "adopt", "--force"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseArguments(tc.raw)
			if err != nil {
				t.Fatalf("ParseArguments: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseArguments = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseArgumentsReportsMissingSubscriptionURL(t *testing.T) {
	_, err := ParseArguments([]string{"-s"})
	if err == nil || err.Error() != "usage: mihomo-manager -s <url>" {
		t.Fatalf("error = %v, want usage diagnostic", err)
	}
}
