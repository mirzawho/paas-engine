// Package buildinfo reports the identity injected at build time.
package buildinfo

import "runtime"

var (
	version   = "unknown"
	gitCommit = "unknown"
	buildDate = "unknown"
)

type Identity struct {
	Version   string `json:"version"`
	GitCommit string `json:"gitCommit"`
	BuildDate string `json:"buildDate"`
	GoVersion string `json:"goVersion"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

func Current() Identity {
	return Identity{Version: version, GitCommit: gitCommit, BuildDate: buildDate, GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH}
}
