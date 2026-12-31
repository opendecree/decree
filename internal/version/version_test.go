package version

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestResolve(t *testing.T) {
	installed := &debug.BuildInfo{Main: debug.Module{Version: "v0.12.0-alpha.6"}}
	local := &debug.BuildInfo{
		Main:     debug.Module{Version: "(devel)"},
		Settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: "bb2a11e"}},
	}
	tests := []struct {
		name                    string
		version, commit         string
		info                    *debug.BuildInfo
		wantVersion, wantCommit string
	}{
		{"release build", "1.2.3", "abc1234", local, "1.2.3", "abc1234"},
		{"go install", unsetVersion, unsetCommit, installed, "0.12.0-alpha.6", unsetCommit},
		{"local build", unsetVersion, unsetCommit, local, unsetVersion, "bb2a11e"},
		{"no build info", unsetVersion, unsetCommit, nil, unsetVersion, unsetCommit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotVersion, gotCommit := resolve(tt.version, tt.commit, tt.info)
			assert.Equal(t, tt.wantVersion, gotVersion)
			assert.Equal(t, tt.wantCommit, gotCommit)
		})
	}
}
