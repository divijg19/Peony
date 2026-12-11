// Package version resolves the Peony version shown by the CLI and Bloom.
package version

import "runtime/debug"

// Version is the release version. Release builds inject it with:
//
//	-ldflags "-X github.com/divijg19/peony/internal/version.Version=vX.Y.Z"
//
// Local builds fall back to Go's module build info and finally to "dev".
var Version = ""

// Current returns the version to display.
func Current() string {
	if Version != "" {
		return Version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return "dev"
}
