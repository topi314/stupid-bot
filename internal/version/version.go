// Package version says which build is running. Version and Commit are embedded into the binary when building it:
//
//	go build -ldflags "-X github.com/topi314/stupid-bot/internal/version.Version=master -X github.com/topi314/stupid-bot/internal/version.Commit=$(git rev-parse HEAD)"
package version

import "runtime/debug"

var (
	// Version is the branch or tag the binary was built from, dev without one.
	Version = "dev"
	// Commit is the commit the binary was built from.
	Commit = "unknown"
	// GoVersion is the Go version the binary was built with.
	GoVersion = goVersion()
)

func goVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info.GoVersion
	}
	return "unknown"
}
