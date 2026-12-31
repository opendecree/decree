package main

import (
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
)

const (
	unsetVersion = "dev"
	unsetCommit  = "unknown"
)

// Set at build time via ldflags. Builds without them, such as go install, fall
// back to what Go records in the binary.
var (
	cliVersion = unsetVersion
	cliCommit  = unsetCommit
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the CLI version",
	RunE: func(cmd *cobra.Command, args []string) error {
		info, _ := debug.ReadBuildInfo()
		fmt.Println(versionString(cliVersion, cliCommit, info))
		return nil
	},
}

// versionString describes the build. Values set via ldflags take precedence over
// info, which may be nil. An unknown commit is left out.
func versionString(version, commit string, info *debug.BuildInfo) string {
	if info != nil {
		if v := info.Main.Version; version == unsetVersion && v != "" && v != "(devel)" {
			version = strings.TrimPrefix(v, "v")
		}
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && commit == unsetCommit && s.Value != "" {
				commit = s.Value
			}
		}
	}
	if commit == unsetCommit {
		return "decree " + version
	}
	return fmt.Sprintf("decree %s (commit %s)", version, commit)
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
