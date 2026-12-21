// Package version says which build is running. Go embeds it into the binary when it is built from a git checkout.
package version

import "runtime/debug"

var (
	// Version is the module version, from the git tag or a pseudo-version like v0.0.0-20261221164454-6e97a30e8f1c, dev
	// without build info.
	Version = "dev"
	// Commit is the commit the binary was built from, with "+dirty" when it had uncommitted changes.
	Commit = "unknown"
	// GoVersion is the Go version the binary was built with.
	GoVersion = "unknown"
	// SourceURL is where the code is, from the module path like https://github.com/topi314/stupid-bot.
	SourceURL = ""
)

func init() {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	GoVersion = info.GoVersion
	if info.Main.Path != "" {
		SourceURL = "https://" + info.Main.Path
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		Version = info.Main.Version
	}

	var modified bool
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			Commit = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if modified && Commit != "unknown" {
		Commit += "+dirty"
	}
}
