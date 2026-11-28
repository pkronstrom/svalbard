// Package catalog holds the built-in recipes and presets, embedded so the
// host CLI ships them inside its binary. The host CLI's own catalog package
// loads and validates them.
package catalog

import "embed"

// FS holds recipes/ and presets/. Embedding leaves out names that start with
// "." or "_"; the host CLI also skips *.local.* files, and its tests check
// that nothing gitignored, such as a builder's node_modules, came along.
//
//go:embed recipes presets
var FS embed.FS
