// Package version holds build metadata injected at compile time via ldflags.
package version

import "fmt"

var (
	// Version is the release identifier (for example, a git tag).
	Version = "dev"
	// Commit is the short git commit hash.
	Commit = "none"
	// Date is the UTC build timestamp.
	Date = "unknown"
	// Source marks non-release local builds so self-update skips them.
	Source = "release"
)

// String formats the full build version.
func String() string {
	if Commit == "" || Commit == "none" {
		return Version
	}
	return fmt.Sprintf("%s (%s, %s)", Version, Commit, Date)
}
