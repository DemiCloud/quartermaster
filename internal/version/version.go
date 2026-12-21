// Package version holds build metadata injected via -ldflags.
package version

import "fmt"

var (
	Version   = "dev"
	Commit    = "none"
	BuildDate = "unknown"
	BuiltBy   = "unknown"
)

// Print returns the one-line version string.
func Print() string {
	return fmt.Sprintf("qm %s (%s, %s, %s)", Version, Commit, BuildDate, BuiltBy)
}
