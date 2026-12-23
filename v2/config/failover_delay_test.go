package config

import (
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// The lowest and balance groups open a connection their server holds up through another (hiddify-app #3052).
func TestGroupsFailOver(t *testing.T) {
	for _, mode := range []string{DefaultProxyLowest, DefaultProxyStable, DefaultProxySpread, DefaultProxyFirstAlive} {
		opt := DefaultHiddifyOptions()
		opt.DefaultProxy = mode
		if got := balanceGroupOptions(opt, []string{"a", "b"}).FailoverDelay; got != BalancerFailoverDelay {
			t.Fatalf("%s: balance has failover_delay %v", mode, got.Build())
		}
	}
	opt := DefaultHiddifyOptions()
	built, err := BuildConfig(t.Context(), opt, &ReadOptions{Options: &option.Options{Outbounds: []option.Outbound{
		{Type: C.TypeSOCKS, Tag: "a", Options: &option.SOCKSOutboundOptions{ServerOptions: option.ServerOptions{Server: "192.0.2.1", ServerPort: 1080}}},
		{Type: C.TypeSOCKS, Tag: "b", Options: &option.SOCKSOutboundOptions{ServerOptions: option.ServerOptions{Server: "192.0.2.2", ServerPort: 1080}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	groups := 0
	for _, outbound := range built.Outbounds {
		if group, isBalancer := outbound.Options.(*option.BalancerOutboundOptions); isBalancer {
			groups++
			if group.FailoverDelay != BalancerFailoverDelay {
				t.Errorf("%s has failover_delay %v", outbound.Tag, group.FailoverDelay.Build())
			}
			if group.SiteFailures != BalancerSiteFailures || group.FailoverMembers != 3 || group.FailoverInvalidAfter != 5 {
				t.Errorf("%s has site_failures %d", outbound.Tag, group.SiteFailures)
			}
		}
	}
	if groups != 2 {
		t.Fatalf("%d balancers built, want lowest and balance", groups)
	}
}

func TestKeepTopSpare(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		set, want int
	}{
		{DefaultProxyLowest, 1, 3}, {DefaultProxySpread, 2, 3}, {DefaultProxyLowest, 5, 5}, {DefaultProxyFirst, 1, 1},
		{DefaultProxyLowest, 0, 0}, {DefaultProxyLowest, -1, -1}, {DefaultProxyLowest, KeepTopAnswering, KeepTopAnswering},
	} {
		if got := keepTopSpare(&HiddifyOptions{DefaultProxy: tc.mode, KeepTop: tc.set}); got != tc.want {
			t.Errorf("%s, keep top %d: keeps %d, want %d", tc.mode, tc.set, got, tc.want)
		}
	}
}
