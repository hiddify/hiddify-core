//go:build !with_tailscale

package config

// tailscaleIncluded says whether this build has Tailscale. The iOS one does not (Makefile).
var tailscaleIncluded = false
