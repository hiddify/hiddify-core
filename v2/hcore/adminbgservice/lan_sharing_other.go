//go:build !windows

package adminbgservice

type noLanFirewall struct{}

func platformLanFirewall() lanFirewall { return noLanFirewall{} }

func (noLanFirewall) Allow(uint16) error { return nil }
func (noLanFirewall) Remove() error      { return nil }
