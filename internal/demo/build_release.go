//go:build !demo

package demo

// Build is false in every build without the "demo" tag, the release
// included.
const Build = false
