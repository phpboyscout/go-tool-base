//go:build !e2e_unverified

package main

// pluginsUnverified is a constant, as a generated root's is, so only a build
// tag gives the second e2e build its verification-off host (spec 0223 D60).
const pluginsUnverified = false
