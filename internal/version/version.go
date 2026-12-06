// Package version holds the build's version, stamped by the Makefile from
// the latest git tag (git describe), e.g. v0.1.2 or v0.1.2-3-gabc1234-dirty.
package version

// Version is set at build time with
// -ldflags "-X github.com/ack3rs/burnrate/internal/version.Version=v1.2.3".
var Version = "dev"
