//go:build !windows

package adminbgservice

import "github.com/hiddify/hiddify-core/v2/hcore/adminbg"

type noLanFirewall struct{}

func platformLanFirewall() lanFirewall { return noLanFirewall{} }

func (noLanFirewall) Allow(adminbg.Ports) error { return nil }
func (noLanFirewall) Remove() error             { return nil }
