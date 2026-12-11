package cmd

import (
	"fmt"

	"github.com/benoitpetit/xsh/display"
	"github.com/spf13/cobra"
)

// Version is set at build time via ldflags
var Version = "0.2.4"

// Commit and BuildDate are injected by Makefile/release builds.
var Commit = "unknown"
var BuildDate = "unknown"

// VersionInfo returns a stable, human-readable build identifier.
func VersionInfo() string {
	return fmt.Sprintf("%s (commit %s, built %s)", Version, Commit, BuildDate)
}

var versionCheck bool

// versionCmd represents the version command
var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the version number of xsh",
	Long:  "Print the version number of xsh. With --check, also resolve the latest stable release (git.gay first, GitHub as fallback) and report whether an update is available.",
	RunE: func(cmd *cobra.Command, args []string) error {
		info := map[string]string{
			"version":    Version,
			"commit":     Commit,
			"build_date": BuildDate,
		}
		printVersion := func() {
			fmt.Println(display.Title(fmt.Sprintf("xsh version %s", VersionInfo())))
		}
		if versionCheck {
			client := releaseHTTPClient()
			tag, source, err := resolveLatestTag(cmd.Context(), client)
			if err != nil {
				return err
			}
			status := "update_available"
			if comparison, cmpErr := compareReleaseVersions(Version, tag); cmpErr == nil && comparison >= 0 {
				status = "up-to-date"
			}
			info["latest_version"] = tag
			info["source"] = source
			info["status"] = status
			printVersion = func() {
				fmt.Println(display.Title(fmt.Sprintf("xsh version %s", VersionInfo())))
				fmt.Fprintf(runtimeOutput(), "xsh %s: latest %s via %s\n", status, tag, source)
			}
		}
		output(info, printVersion)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
	versionCmd.Flags().BoolVar(&versionCheck, "check", false, "Check the latest stable release on git.gay (fallback: GitHub) and report update availability")
}
