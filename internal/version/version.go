// Package version holds the build version of the server.
package version

import (
	"runtime/debug"
	"strings"
)

const (
	unsetVersion = "dev"
	unsetCommit  = "unknown"
)

// Set at build time via:
//
//	go build -ldflags "-X github.com/opendecree/decree/internal/version.Version=1.2.3
//	                    -X github.com/opendecree/decree/internal/version.Commit=abc1234"
//
// Builds without these flags, such as go install, fall back to what Go records
// in the binary.
var (
	Version = unsetVersion
	Commit  = unsetCommit
)

func init() {
	info, _ := debug.ReadBuildInfo()
	Version, Commit = resolve(Version, Commit, info)
}

// resolve fills in unset values from info, which may be nil. Go records no commit
// for go install, so it can stay unknown.
func resolve(version, commit string, info *debug.BuildInfo) (string, string) {
	if info == nil {
		return version, commit
	}
	if v := info.Main.Version; version == unsetVersion && v != "" && v != "(devel)" {
		version = strings.TrimPrefix(v, "v")
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && commit == unsetCommit && s.Value != "" {
			commit = s.Value
		}
	}
	return version, commit
}
