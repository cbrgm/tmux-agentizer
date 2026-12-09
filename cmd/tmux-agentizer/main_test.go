package main

import (
	"runtime/debug"
	"testing"
)

func TestVersion(t *testing.T) {
	toolchain := &debug.BuildInfo{
		Main: debug.Module{Version: "v1.2.3"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "0123456789abcdef"},
			{Key: "vcs.time", Value: "2026-12-08T10:00:00Z"},
		},
	}
	tests := []struct {
		name                    string
		version, revision, date string
		info                    *debug.BuildInfo
		want                    string
	}{
		{"stamped by the Makefile", "1.0.0", "abc1234", "20261201", toolchain, "1.0.0 (revision abc1234, built 20261201)"},
		{"go install of a tag", devVersion, unknown, unknown, toolchain, "1.2.3 (revision 0123456, built 20261208)"},
		{"local go build", devVersion, unknown, unknown, &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "dev (revision unknown, built unknown)"},
		{"no build info", devVersion, unknown, unknown, nil, "dev (revision unknown, built unknown)"},
	}
	for _, tt := range tests {
		if got := version(tt.version, tt.revision, tt.date, tt.info); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}
