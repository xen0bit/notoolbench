// Package buildinfo holds the version metadata stamped into the notoolbench
// binary at link time, by the Makefile and .goreleaser.yaml alike:
//
//	-X github.com/xen0bit/notoolbench/internal/buildinfo.Version=...
package buildinfo

import (
	"fmt"
	"runtime"
)

var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// String is the one-line form printed by `notoolbench version`.
func String() string {
	return fmt.Sprintf("notoolbench %s (commit %s, built %s, %s/%s)",
		Version, Commit, Date, runtime.GOOS, runtime.GOARCH)
}
