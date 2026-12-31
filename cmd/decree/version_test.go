package main

import (
	"runtime/debug"
	"testing"
)

func TestVersionString(t *testing.T) {
	installed := &debug.BuildInfo{Main: debug.Module{Version: "v0.12.0-alpha.6"}}
	local := &debug.BuildInfo{
		Main:     debug.Module{Version: "(devel)"},
		Settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: "bb2a11e"}},
	}
	tests := []struct {
		name            string
		version, commit string
		info            *debug.BuildInfo
		want            string
	}{
		{"release build", "1.2.3", "abc1234", local, "decree 1.2.3 (commit abc1234)"},
		{"go install", unsetVersion, unsetCommit, installed, "decree 0.12.0-alpha.6"},
		{"local build", unsetVersion, unsetCommit, local, "decree dev (commit bb2a11e)"},
		{"no build info", unsetVersion, unsetCommit, nil, "decree dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := versionString(tt.version, tt.commit, tt.info); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
