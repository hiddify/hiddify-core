//go:build darwin && !ios

package ffi

import (
	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/hiddify/hiddify-core/v2/hcore/adminbgservice"
)

// The packet tunnel's control port serves a reload (iOS has no such port).
func init() { adminbg.ExtensionControl = adminbgservice.RegisterTunnelControl }
