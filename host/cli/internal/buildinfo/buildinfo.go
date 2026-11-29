// Package buildinfo holds what this binary knows about its own build, for
// the parts that report it: the CLI sets Version when it starts.
package buildinfo

// Version is the release this binary was built from ("dev" for a local
// build). The release build stamps cli.Version, which the CLI copies here.
var Version = "dev"
