package config

import (
	"testing"

	"github.com/sagernet/sing-box/option"
)

func TestAppleKillSwitchStack(t *testing.T) {
	for setting, want := range map[string]string{"system": "", "mixed": "", "gvisor": "gvisor", "sing15": ""} {
		hopts := DefaultHiddifyOptions()
		hopts.EnableTun, hopts.TUNStack = true, setting
		var options option.Options
		if err := setInbound(&options, hopts); err != nil {
			t.Fatal(err)
		}
		replaced := AppleKillSwitchStack(&options)
		if got := options.Inbounds[0].Options.(*option.TunInboundOptions).Stack; got != want {
			t.Errorf("%s: stack %q, want %q", setting, got, want)
		}
		if (replaced != "") != (setting == "system" || setting == "mixed") {
			t.Errorf("%s: replaced %q", setting, replaced)
		}
	}
}
