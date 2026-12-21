// Package version says which build is running. The image sets it through the environment instead of the linker, so
// the binary only depends on the code.
package version

import (
	"os"
	"runtime/debug"
)

var (
	// Version is the branch or tag the image was built from, dev without one.
	Version = env("STUPIDBOT_VERSION", "dev")
	// Commit is the commit the image was built from.
	Commit = env("STUPIDBOT_COMMIT", "unknown")
	// GoVersion is the Go version the binary was built with.
	GoVersion = goVersion()
)

func env(name string, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func goVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info.GoVersion
	}
	return "unknown"
}
